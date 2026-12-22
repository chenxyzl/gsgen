package internal

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Gen 对外的生成接口
func Gen(dir string, fileSuffix []string, exportSetter bool, exportBson bool, headAnnotations []string, ignoreCheckIdents []string) {
	//读取带处理文件列表
	targetFiles := readFileList(dir, fileSuffix)
	if len(targetFiles) == 0 {
		fmt.Printf("dir:%v not found file with suffix:%v\n", dir, fileSuffix)
		return
	}
	cache := make(map[string]packageNames)
	for _, file := range targetFiles {
		dir := filepath.Dir(file)
		if cache[dir] == nil {
			cache[dir] = collectTopLevelNames(dir)
		}
		genFile(cache[dir], file, exportSetter, exportBson, headAnnotations, ignoreCheckIdents)
	}
}

// readFileList 读取需要生成的文件列表
func readFileList(dir string, fileSuffix []string) []string {
	var targetFiles []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		//递归遍历目录,跳过子目录本身,只处理文件
		if info.IsDir() {
			return nil
		}
		//只读取对应后缀的文件
		found := false
		for _, fs := range fileSuffix {
			if strings.HasSuffix(info.Name(), fs) {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
		targetFiles = append(targetFiles, path)
		return nil
	})
	if err != nil {
		panic(err)
	}
	return targetFiles
}

// sourceImport 记录源文件 import 的路径。
type sourceImport struct {
	path     string
	explicit bool
}

// assignedImport 记录生成代码为外部包分配的局部导入名和输出别名。
type assignedImport struct {
	name  string
	alias string
}

// codeImport 记录生成文件需要写入的导入路径和可选别名。
type codeImport struct {
	path  string
	alias string
}

// genContext 单个文件的生成上下文,替代原先的包级可变全局状态,便于并发与测试
type genContext struct {
	packageNames    map[string]bool
	sourceImports   map[string]sourceImport
	importAliases   map[string]assignedImport //导入路径 -> 分配的局部名/别名
	usedImportNames map[string]bool
	recvName        string
	dataName        string
}

func (c *genContext) recv() string {
	if c != nil && c.recvName != "" {
		return c.recvName
	}
	return "s"
}

func (c *genContext) dataParam() string {
	if c != nil && c.dataName != "" {
		return c.dataName
	}
	return "data"
}

func (c *genContext) safeIdent(preferred string) string {
	if !c.packageNames[preferred] {
		return preferred
	}
	for i := 0; ; i++ {
		cand := fmt.Sprintf("gsgen%s%d", preferred, i)
		if !reservedImportNames[cand] && !c.packageNames[cand] && !c.usedImportNames[cand] {
			c.usedImportNames[cand] = true
			return cand
		}
	}
}

// reservedImportNames 生成代码实际引用的导入名、可能遮蔽类型的接收者/参数以及用到的预声明标识符。
var reservedImportNames = map[string]bool{
	"fmt": true, "json": true, "bson": true, "gsmodel": true,
	"s": true, "data": true,
	"any": true, "byte": true, "error": true, "nil": true, "string": true, "uint64": true,
}

type packageNames map[string]map[string]bool

// 每个目录只扫描一次，按包隔离内部和外部测试声明。
func collectTopLevelNames(dir string) packageNames {
	entries, err := os.ReadDir(dir)
	if err != nil {
		panic(err)
	}
	packages := make(packageNames)
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		filename := filepath.Join(dir, name)
		data, err := os.ReadFile(filename)
		if err != nil {
			panic(err)
		}
		if bytes.HasPrefix(data, []byte(generatedHeader)) {
			continue
		}
		f, _ := parser.ParseFile(fset, filename, data, parser.SkipObjectResolution)
		if f == nil || f.Name == nil {
			continue
		}
		names := packages[f.Name.Name]
		if names == nil {
			names = make(map[string]bool)
			packages[f.Name.Name] = names
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch sp := spec.(type) {
					case *ast.TypeSpec:
						if sp.Name.Name != "_" {
							names[sp.Name.Name] = true
						}
					case *ast.ValueSpec:
						for _, id := range sp.Names {
							if id.Name != "_" {
								names[id.Name] = true
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name != "_" {
					names[d.Name.Name] = true
				}
			}
		}
	}
	return packages
}

// assignImport 为外部包分配不与生成代码冲突的局部名。
func (c *genContext) assignImport(p, preferred string) string {
	if a, ok := c.importAliases[p]; ok {
		return a.name
	}
	name := preferred
	if name == "" || reservedImportNames[name] || c.packageNames[name] || c.usedImportNames[name] {
		for i := 0; ; i++ {
			cand := fmt.Sprintf("gsgenpkg%d", i)
			if !reservedImportNames[cand] && !c.packageNames[cand] && !c.usedImportNames[cand] {
				name = cand
				break
			}
		}
	}
	c.usedImportNames[name] = true
	c.importAliases[p] = assignedImport{name: name, alias: name}
	return name
}

// 固定依赖优先沿用默认名。与包声明冲突时和外部类型共用别名分配器。
func (c *genContext) addImports(files ...*ast.File) {
	renames := map[string]string{}
	for _, p := range []string{"fmt", "encoding/json", "github.com/chenxyzl/gsgen/gsmodel", "go.mongodb.org/mongo-driver/bson"} {
		name := path.Base(p)
		if _, exists := c.importAliases[p]; exists || c.packageNames[name] {
			renames[name] = c.assignImport(p, name)
		} else {
			c.importAliases[p] = assignedImport{name: name}
		}
	}
	for _, file := range files {
		used := map[string]bool{}
		ast.Inspect(file, func(node ast.Node) bool {
			if sel, ok := node.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok {
					if alias, ok := renames[id.Name]; ok {
						id.Name = alias
					}
					used[id.Name] = true
				}
			}
			return true
		})
		var imports []codeImport
		for p, a := range c.importAliases {
			if used[a.name] {
				imports = append(imports, codeImport{path: p, alias: a.alias})
			}
		}
		addImport(file, imports...)
	}
}

// genFile 生成文件
func genFile(packages packageNames, sourceFile string, exportSetter, exportBson bool, headAnnotations []string, ignoreCheckIdents []string) {
	ctx := &genContext{}
	needDirty := false
	if exportBson {
		needDirty = true
	}
	// 解析源代码
	fileSet := token.NewFileSet()
	srcFile, err := parser.ParseFile(fileSet, sourceFile, nil, parser.ParseComments)
	if err != nil {
		panic(fmt.Sprintf("Failed to parse source fild:%vcode: %v", sourceFile, err))
	}
	ctx.sourceImports = make(map[string]sourceImport)
	ctx.importAliases = make(map[string]assignedImport)
	ctx.usedImportNames = make(map[string]bool)
	ctx.packageNames = packages[srcFile.Name.Name]
	ctx.recvName = ctx.safeIdent("s")
	ctx.dataName = ctx.safeIdent("data")
	for _, spec := range srcFile.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if spec.Name != nil {
			if spec.Name.Name == "_" || spec.Name.Name == "." {
				continue
			}
			ctx.sourceImports[spec.Name.Name] = sourceImport{path: p, explicit: true}
			continue
		}
		name := path.Base(p)
		if old, ok := ctx.sourceImports[name]; !ok {
			ctx.sourceImports[name] = sourceImport{path: p}
		} else if !old.explicit {
			// 多个隐式路径同名，引用时要求显式别名。
			ctx.sourceImports[name] = sourceImport{}
		}
	}

	genAstFile := &ast.File{Name: srcFile.Name, Decls: []ast.Decl{}}
	bsonAstFile := &ast.File{Name: srcFile.Name, Decls: []ast.Decl{}}

	ast.Inspect(srcFile, func(n ast.Node) bool {
		if n == nil {
			return true
		}
		//
		switch typ := n.(type) {
		case *ast.GenDecl:
		case *ast.TypeSpec:
			structType, structTypeOk := typ.Type.(*ast.StructType)
			if !structTypeOk {
				return true
			}
			//检查需要生成的Field
			fields := checkStructField(ctx, typ.Name, structType, needDirty, exportBson, ignoreCheckIdents)
			//
			generate(ctx, genAstFile, typ.Name, fields, exportSetter, needDirty)
			//bson 开始生成
			if exportBson {
				generateBson(ctx, bsonAstFile, typ.Name, fields, exportSetter)
			}
		case *ast.File, *ast.Ident, *ast.ImportSpec: //ignore
		default:
			//panic(fmt.Errorf("文件:%v 不允许有定义model以外的代码(头文件不好处理,解决后可能会放开限制)", srcFile.Name))
		}
		return true
	})

	ctx.addImports(genAstFile, bsonAstFile)
	genFileName := strings.TrimSuffix(sourceFile, ".go") + ".gen.go"
	printOutFile(fileSet, genAstFile, genFileName, headAnnotations)
	fmt.Printf("输出：%v 完成\n", genFileName)

	if exportBson {
		bsonFileName := strings.TrimSuffix(sourceFile, ".go") + ".bson.go"
		printOutFile(fileSet, bsonAstFile, bsonFileName, headAnnotations)
		fmt.Printf("输出：%v 完成\n", bsonFileName)
	}
}

// generate 生成全部
func generate(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field, exportSetter bool, needDirty bool) {
	for idx, field := range fields {
		generateGetters(ctx, file, structTypeExpr, field)
		generateSetters(ctx, file, structTypeExpr, field, idx, exportSetter, needDirty)
	}
	genString(ctx, file, structTypeExpr, fields)
	genJsonMarshal(ctx, file, structTypeExpr, fields)
	genJsonUnmarshal(ctx, file, structTypeExpr, fields, exportSetter)
	genClone(ctx, file, structTypeExpr)
}

// generateClean 生成clean
func generateClean(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field) {
	recv := ctx.recv()
	var cleanStructBody []ast.Stmt
	for _, field := range fields {
		if isBasicType1(field.Type) {
			continue
		}
		name := field.Names[0].Name                            //已提前检查
		cleanStructBody = append(cleanStructBody, &ast.IfStmt{ //field设置自己的dirtyIdx
			Cond: &ast.BinaryExpr{
				X: &ast.BinaryExpr{
					X:  selector(recv, name),
					Op: token.NEQ,
					Y:  &ast.Ident{Name: "nil"},
				},
				Op: token.LAND,
				Y:  &ast.CallExpr{Fun: selector(recv, name, "IsDirty")},
			},
			Body: &ast.BlockStmt{
				List: []ast.Stmt{
					&ast.ExprStmt{
						X: &ast.CallExpr{
							Fun: &ast.SelectorExpr{
								X:   selector(recv, name),
								Sel: ast.NewIdent("CleanDirty"),
							},
							Args: []ast.Expr{},
						},
					},
				},
			},
		})
	}
	//生成clean方法
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Name: ast.NewIdent("CleanDirty"),
		Type: &ast.FuncType{},
		Recv: recvS(recv, structTypeExpr),
		Body: &ast.BlockStmt{
			List: append([]ast.Stmt{ //先clean自己
				&ast.ExprStmt{
					X: &ast.CallExpr{
						Fun: &ast.SelectorExpr{
							X:   selector(recv, "DirtyModel"),
							Sel: ast.NewIdent("CleanDirty"),
						},
						Args: []ast.Expr{},
					},
				},
			},
				cleanStructBody...,
			),
		},
	})
}
