package internal

import (
	"go/ast"
	"go/token"
	"strconv"
)

// generateBson 生成bson的marshal/unmarshal方法
func generateBson(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field, needSetter bool) {
	genBsonMarshal(ctx, file, structTypeExpr, fields)
	genBsonUnmarshal(ctx, file, structTypeExpr, fields, needSetter)
	genBuildBson(ctx, file, structTypeExpr, fields)
	generateClean(ctx, file, structTypeExpr, fields)
}

// ProxyBSON 让驱动按上下文编码文档或值，并由驱动处理 nil 指针。
func genBsonMarshal(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field) {
	recv := ctx.recv()
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Recv: recvVal(recv, structTypeExpr),
		Name: ast.NewIdent("ProxyBSON"),
		Type: &ast.FuncType{Params: &ast.FieldList{}, Results: &ast.FieldList{List: []*ast.Field{
			{Type: ast.NewIdent("any")}, {Type: ast.NewIdent("error")},
		}}},
		Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{
			buildUnnamedStructWithValue(recv, bsonFields(fields)), ast.NewIdent("nil"),
		}}}},
	})
}

// genBsonUnmarshal bson的Unmarshal
func genBsonUnmarshal(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field, needSetter bool) {
	recv := ctx.recv()
	data := ctx.dataParam()
	bFields := bsonFields(fields) //排除 bson:"-" 的字段
	var setList []ast.Stmt
	for _, field := range bFields {
		name := field.Names[0].Name //已提前检查
		setList = append(setList, &ast.ExprStmt{
			X: &ast.CallExpr{
				Fun:  selector(recv, fieldNameToSetter(name, needSetter)),
				Args: []ast.Expr{&ast.SelectorExpr{X: ast.NewIdent("doc"), Sel: ast.NewIdent(wireFieldName(bFields, name))}},
			},
		})
	}

	f := &ast.FuncDecl{
		Recv: recvS(recv, structTypeExpr),
		Name: ast.NewIdent("UnmarshalBSON"),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{
					{
						Names: []*ast.Ident{ast.NewIdent(data)},
						Type:  &ast.ArrayType{Elt: ast.NewIdent("byte")},
					},
				},
			},
			Results: &ast.FieldList{
				List: []*ast.Field{
					{Type: ast.NewIdent("error")},
				},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.AssignStmt{
					Lhs: []ast.Expr{&ast.Ident{Name: "doc"}},
					Tok: token.DEFINE,
					Rhs: []ast.Expr{
						&ast.CompositeLit{
							Type: buildUnnamedStruct(bFields),
						},
					},
				},
				&ast.IfStmt{
					Init: &ast.AssignStmt{
						Lhs: []ast.Expr{&ast.Ident{Name: "err"}},
						Tok: token.DEFINE,
						Rhs: []ast.Expr{&ast.CallExpr{
							Fun:  selector("bson", "Unmarshal"),
							Args: []ast.Expr{ast.NewIdent(data), &ast.UnaryExpr{Op: token.AND, X: ast.NewIdent("doc")}},
						}},
					},
					Cond: notNil("err"),
					Body: &ast.BlockStmt{
						List: []ast.Stmt{
							&ast.ReturnStmt{
								Results: []ast.Expr{
									&ast.Ident{Name: "err"},
								},
							},
						},
					},
					Else: nil,
				},
			},
		},
	}
	//setter
	f.Body.List = append(f.Body.List, setList...)
	//return
	f.Body.List = append(f.Body.List, &ast.ReturnStmt{
		Results: []ast.Expr{
			ast.NewIdent("nil"),
		},
	})
	//all
	file.Decls = append(file.Decls, f)
}

// genBuildBson bson的增量更新
func genBuildBson(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field) {
	recv := ctx.recv()
	var dirtyList []ast.Stmt
	for idx, field := range fields {
		tag := parseBSONTag(field)
		if tag.ignore {
			continue
		} // 保留原始下标以对齐脏标记
		name := field.Names[0].Name
		path := &ast.CallExpr{Fun: selector("gsmodel", "MakeBsonKey"), Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(tag.name)}, ast.NewIdent("preKey")}}
		value := selector(recv, name)
		call := func(fun ast.Expr, args ...ast.Expr) ast.Stmt {
			return &ast.ExprStmt{X: &ast.CallExpr{Fun: fun, Args: args}}
		}
		m := ast.NewIdent("m")
		set := call(selector("gsmodel", "AddSetDirtyM"), m, path, value)
		unset := call(selector("gsmodel", "AddUnsetDirtyM"), m, path)
		var update ast.Stmt = set
		if !isBasicType1(field.Type) {
			var empty ast.Stmt = unset
			if !tag.omitEmpty {
				empty = call(selector("gsmodel", "AddSetDirtyM"), m, path, ast.NewIdent("nil"))
			}
			update = &ast.IfStmt{
				Cond: &ast.BinaryExpr{X: value, Op: token.EQL, Y: ast.NewIdent("nil")},
				Body: &ast.BlockStmt{List: []ast.Stmt{empty}},
				Else: &ast.IfStmt{
					Cond: &ast.CallExpr{Fun: selector(recv, "DirtyModel", "IsReplaced"), Args: []ast.Expr{dirtyMask(idx)}},
					Body: &ast.BlockStmt{List: []ast.Stmt{set}},
					Else: &ast.BlockStmt{List: []ast.Stmt{call(selector(recv, name, "BuildBson"), m, path)}},
				},
			}
		} else if tag.omitEmpty {
			update = &ast.IfStmt{Cond: &ast.CallExpr{Fun: selector("gsmodel", "IsZero"), Args: []ast.Expr{value}}, Body: &ast.BlockStmt{List: []ast.Stmt{unset}}, Else: &ast.BlockStmt{List: []ast.Stmt{set}}}
		}
		dirtyBody := &ast.IfStmt{
			Cond: &ast.BinaryExpr{X: &ast.BinaryExpr{X: ast.NewIdent("dirty"), Op: token.AND, Y: dirtyMask(idx)}, Op: token.NEQ, Y: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			Body: &ast.BlockStmt{List: []ast.Stmt{update}},
		}
		dirtyList = append(dirtyList, dirtyBody)
	}

	f := &ast.FuncDecl{
		Recv: recvS(recv, structTypeExpr),
		Name: ast.NewIdent("BuildBson"),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{
					{
						Names: []*ast.Ident{ast.NewIdent("m")},
						Type:  selector("bson", "M"),
					},
					{
						Names: []*ast.Ident{ast.NewIdent("preKey")},
						Type:  ast.NewIdent("string"),
					},
				},
			},
			Results: &ast.FieldList{
				List: []*ast.Field{},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.AssignStmt{
					Lhs: []ast.Expr{&ast.Ident{Name: "dirty"}},
					Tok: token.DEFINE,
					Rhs: []ast.Expr{
						&ast.CallExpr{
							Fun:  selector(recv, "DirtyModel", "GetDirty"),
							Args: []ast.Expr{},
						},
					},
				},
				&ast.IfStmt{ //field设置自己的dirtyIdx
					Cond: &ast.BinaryExpr{
						X:  &ast.Ident{Name: "dirty"},
						Op: token.EQL,
						Y:  &ast.BasicLit{Kind: token.INT, Value: "0"},
					},
					Body: &ast.BlockStmt{
						List: []ast.Stmt{
							&ast.ReturnStmt{
								Results: []ast.Expr{},
							},
						},
					},
					Else: nil,
				},
			},
		},
	}
	//setter
	f.Body.List = append(f.Body.List, dirtyList...)
	//return
	f.Body.List = append(f.Body.List, &ast.ReturnStmt{
		Results: []ast.Expr{},
	})
	//all
	file.Decls = append(file.Decls, f)
}
