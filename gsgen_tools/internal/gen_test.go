package internal

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func generateWide(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	var src strings.Builder
	src.WriteString("package wide\nimport \"github.com/chenxyzl/gsgen/gsmodel\"\ntype Wide struct {\ngsmodel.DirtyModel `bson:\"-\"`\n")
	for i := 0; i < n-1; i++ {
		fmt.Fprintf(&src, "f%d int `bson:\"k%d,omitempty\"`\n", i, i)
	}
	src.WriteString("last *Wide `bson:\"last\"`\n}\n")
	src.WriteString("type ItemID uint64\ntype Inventory struct {\ngsmodel.DirtyModel `bson:\"-\"`\nitems *gsmodel.DMap[ItemID,int] `bson:\"items\"`\n}\n")
	if err := os.WriteFile(filepath.Join(dir, "wide.model.go"), []byte(src.String()), 0600); err != nil {
		t.Fatal(err)
	}
	Gen(dir, []string{".model.go"}, true, true, nil, nil)
	return dir
}

func TestFieldLimit(t *testing.T) {
	defer func() {
		if v := recover(); v == nil || !strings.Contains(fmt.Sprint(v), "64") {
			t.Fatalf("expected field limit, got %v", v)
		}
	}()
	generateWide(t, 65)
}

func TestCompiledModel(t *testing.T) {
	dir := generateWide(t, 64)
	generated, err := os.ReadFile(filepath.Join(dir, "wide.model.bson.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated), "s.last != nil && s.last.IsDirty()") {
		t.Fatalf("missing CleanDirty optimization in generated code")
	}
	const test = `package wide
import (
 "testing"
 "github.com/chenxyzl/gsgen/gsmodel"
 "go.mongodb.org/mongo-driver/bson"
 "reflect"
)
func TestNamedKey(t *testing.T){
 r:=new(Inventory)
 r.SetItems(gsmodel.NewDMap[ItemID,int]())
 r.CleanDirty()
 r.GetItems().Set(17,4)
 m:=bson.M{}
 r.BuildBson(m,"")
 if !reflect.DeepEqual(m,bson.M{"$set":bson.M{"items.17":4}}){t.Fatal(m)}
}
func TestHighBit(t *testing.T){
 r:=new(Wide)
 b,err:=bson.Marshal(r)
 if err!=nil || bson.Raw(b).Lookup("last").Type!=bson.TypeNull {t.Fatalf("%v %v",b,err)}
 c:=new(Wide)
 r.SetLast(c)
 if r.GetDirty()!=uint64(1)<<63 {t.Fatal(r.GetDirty())}
 r.CleanDirty()
 c.SetF62(42)
 m:=bson.M{}
 r.BuildBson(m,"top")
 if !reflect.DeepEqual(m,bson.M{"$set":bson.M{"top.last.k62":42}}){t.Fatal(m)}
 r.CleanDirty()
 c.SetF62(0)
 m=bson.M{}
 r.BuildBson(m,"")
 if !reflect.DeepEqual(m,bson.M{"$unset":bson.M{"last.k62":""}}){t.Fatal(m)}
}
`
	if err := os.WriteFile(filepath.Join(dir, "wide_test.go"), []byte(test), 0600); err != nil {
		t.Fatal(err)
	}
	runGeneratedTests(t, dir)
}

func runGeneratedTests(t *testing.T, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", append([]string{"test", "-count=1"}, files...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestWireFieldsAndIgnoredImports(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const header = "package demo\nimport \"github.com/chenxyzl/gsgen/gsmodel\"\n"
	write("special.model.go", header+
		"type Special struct {\n"+
		"gsmodel.DirtyModel `bson:\"-\"`\n"+
		"_id int64 `bson:\"_id\"`\n"+
		"x_id int64 `bson:\"x_id\"`\n"+
		"名称 string `bson:\",omitempty\" json:\"label\"`\n"+
		"école int `bson:\"\"`\n"+
		"next *Special `bson:\"next,omitempty\"`\n"+
		"}\n")
	write("ignored.model.go", header+
		"import \"github.com/chenxyzl/gsgen/example/common\"\n"+
		"type Ignored struct {gsmodel.DirtyModel `bson:\"-\"`; x int `bson:\"-\"`; obj *common.Common `bson:\"-\"`}\n")
	Gen(dir, []string{".model.go"}, true, true, nil, []string{"github.com/chenxyzl/gsgen/example/common.Common"})
	write("roundtrip_test.go", `package demo
import (
 "encoding/json"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestSpecial(t *testing.T) {
 r:=new(Special)
 r.Set_id(42)
 r.SetX_id(24)
 r.Set名称("test")
 r.SetÉcole(7)
 check:=func(v *Special,err error){
  t.Helper()
  if err!=nil||v.Get_id()!=42||v.GetX_id()!=24||v.Get名称()!="test"||v.GetÉcole()!=7 {t.Fatalf("bad round trip: %v %v",v,err)}
 }
 check(r.Clone())
 raw,err:=bson.Marshal(r)
 if err!=nil{t.Fatal(err)}
 doc:=bson.Raw(raw)
 for _,key:=range []string{"_id","x_id","名称","école"}{
  if _,err:=doc.LookupErr(key);err!=nil{t.Fatalf("missing %s in %v",key,doc)}
 }
 out:=new(Special)
 check(out,bson.Unmarshal(raw,out))
 data,err:=json.Marshal(r)
 if err!=nil{t.Fatal(err)}
 var keys map[string]any
 if err:=json.Unmarshal(data,&keys);err!=nil||keys["_id"]!=float64(42)||keys["label"]!="test"{t.Fatal(string(data),err)}
 r.CleanDirty()
 r.Set名称("")
 r.SetÉcole(3)
 delta:=bson.M{}
 r.BuildBson(delta,"")
 if delta["$unset"].(bson.M)["名称"]!=""||delta["$set"].(bson.M)["école"]!=3{t.Fatal(delta)}
 defer func(){if recover()==nil {t.Fatal("cycle accepted")}}()
 r.SetNext(r)
}
`)
	runGeneratedTests(t, dir)
}

func TestUnsupportedBuiltinKeys(t *testing.T) {
	for _, key := range []string{"bool", "float64", "uintptr", "complex128", "any"} {
		t.Run(key, func(t *testing.T) {
			dir := t.TempDir()
			src := "package demo\nimport \"github.com/chenxyzl/gsgen/gsmodel\"\ntype M struct{value *gsmodel.AMap[" + key + ",int]}"
			if err := os.WriteFile(filepath.Join(dir, "invalid.model.go"), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := recover(); err == nil || !strings.Contains(fmt.Sprint(err), "Map 键") {
					t.Fatalf("unexpected validation: %v", err)
				}
			}()
			Gen(dir, []string{".model.go"}, true, false, nil, nil)
		})
	}
}

func TestConflictingAccessors(t *testing.T) {
	dir := t.TempDir()
	src := "package demo\ntype M struct{s int; ſ int}"
	if err := os.WriteFile(filepath.Join(dir, "conflict.model.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := recover(); err == nil || !strings.Contains(fmt.Sprint(err), "访问器重名") {
			t.Fatalf("expected accessor conflict, got %v", err)
		}
	}()
	Gen(dir, []string{".model.go"}, true, false, nil, nil)
}

func TestRejectUnsafeFields(t *testing.T) {
	for _, tc := range []struct{ name, fields, reason string }{
		{"dot", "x int `bson:\"a.b\"`", "增量更新路径"},
		{"dollar", "x int `bson:\"$flag,omitempty\"`", "增量更新路径"},
		{"nul", "x int `bson:\"a\\x00b\"`", "增量更新路径"},
		{"inline", "child *M `bson:\",inline\"`", "inline"},
		{"namedInline", "child *M `bson:\"name,omitempty,inline\"`", "inline"},
		{"duplicate", "a int `bson:\"x\"`; b int `bson:\"x,omitempty\"`", "BSON 键重复"},
		{"defaultCollision", "myID int `bson:\",omitempty\"`; b int `bson:\"myid\"`", "BSON 键重复"},
		{"scalarPointer", "x *int `bson:\"x\"`", "基础类型指针"},
		{"ignoredPointer", "x *bool `bson:\"-\"`", "基础类型指针"},
		{"missing", "x int", "缺少 bson 标签"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			src := "package probe\nimport \"github.com/chenxyzl/gsgen/gsmodel\"\ntype M struct{gsmodel.DirtyModel `bson:\"-\"`;" + tc.fields + "}"
			if err := os.WriteFile(filepath.Join(dir, "m.model.go"), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				err := recover()
				if err == nil || !strings.Contains(fmt.Sprint(err), tc.reason) {
					t.Fatalf("want %s, got %v", tc.reason, err)
				}
				for _, name := range []string{"m.model.gen.go", "m.model.bson.go"} {
					if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
						t.Fatalf("unexpected output %s", name)
					}
				}
			}()
			Gen(dir, []string{".model.go"}, true, true, nil, nil)
		})
	}
}

func TestNamedInvalidKeyRejectedByCompiler(t *testing.T) {
	dir := t.TempDir()
	src := "package probe\nimport \"github.com/chenxyzl/gsgen/gsmodel\"\ntype M struct{flags *gsmodel.AMap[Flag,int]}"
	for name, content := range map[string]string{"m.model.go": src, "flag.go": "package probe\ntype Flag bool"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	Gen(dir, []string{".model.go"}, true, false, nil, nil)
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", append([]string{"test"}, files...)...).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "Flag does not satisfy gsmodel.MapKey") {
		t.Fatalf("missing MapKey diagnostic: %s", out)
	}
}

func TestGeneratedIdentifiers(t *testing.T) {
	src := "package probe\ntype M struct{gsmodel.DirtyModel `bson:\"-\"`; child *M `bson:\"child\"`; count int `bson:\"count,omitempty\"`}"
	f, err := parser.ParseFile(token.NewFileSet(), "probe.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	spec := f.Decls[0].(*ast.GenDecl).Specs[0].(*ast.TypeSpec)
	ctx := &genContext{}
	fields := checkStructField(ctx, spec.Name, spec.Type.(*ast.StructType), true, true, nil)
	output := &ast.File{Name: f.Name}
	generate(ctx, output, spec.Name, fields, true, true)
	generateBson(ctx, output, spec.Name, fields, true)
	ast.Inspect(output, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !token.IsIdentifier(id.Name) {
			t.Errorf("invalid identifier %q", id.Name)
		}
		return true
	})
}

func genAliasModel(t *testing.T, alias, ignore string) (string, any) {
	t.Helper()
	dir := t.TempDir()
	src := "package demo\n" +
		"import (\n" +
		"\t" + alias + " \"github.com/chenxyzl/gsgen/example/common\"\n" +
		"\t\"github.com/chenxyzl/gsgen/gsmodel\"\n" +
		")\n" +
		"type AliasModel struct {\n" +
		"\tgsmodel.DirtyModel `bson:\"-\"`\n" +
		"\titem *" + alias + ".Common `bson:\"item\"`\n" +
		"}\n"
	if err := os.WriteFile(filepath.Join(dir, "alias.model.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		Gen(dir, []string{".model.go"}, true, true, nil, []string{ignore})
	}()
	return dir, recovered
}

func TestImportedAliasCompiles(t *testing.T) {
	for _, alias := range []string{"mon", "ext", "fmt", "json", "bson", "s", "data", "doc", "err", "m", "v", "dirty"} {
		t.Run(alias, func(t *testing.T) {
			dir, rec := genAliasModel(t, alias, "github.com/chenxyzl/gsgen/example/common.Common")
			if rec != nil {
				t.Fatalf("unexpected panic: %v", rec)
			}
			gen, err := os.ReadFile(filepath.Join(dir, "alias.model.gen.go"))
			if err != nil {
				t.Fatal(err)
			}
			if alias == "mon" || alias == "ext" {
				if !strings.Contains(string(gen), alias+" \"github.com/chenxyzl/gsgen/example/common\"") {
					t.Fatalf("missing alias import:\n%s", gen)
				}
			}
			runGeneratedTests(t, dir)
		})
	}
}

func TestIgnoreShortNameMatching(t *testing.T) {
	for _, tc := range []struct {
		name    string
		alias   string
		ignore  string
		wantErr bool
	}{
		{"fullPath", "mon", "github.com/chenxyzl/gsgen/example/common.Common", false},
		{"fullPackage", "mon", "github.com/chenxyzl/gsgen/example/common", false},
		{"baseType", "mon", "common.Common", false},
		{"basePackage", "mon", "common", false},
		{"localType", "mon", "mon.Common", false},
		{"localPackage", "mon", "mon", false},
		{"aliasExt", "ext", "ext.Common", false},
		{"badSuffix", "mon", "on", true},
		{"badSuffixType", "mon", "on.Common", true},
		{"badOther", "mon", "notcommon.Common", true},
		{"badAliasSuffix", "ext", "ex.Common", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, rec := genAliasModel(t, tc.alias, tc.ignore)
			if tc.wantErr {
				if rec == nil {
					t.Fatalf("expected rejection for -i %s", tc.ignore)
				}
				return
			}
			if rec != nil {
				t.Fatalf("unexpected panic for -i %s: %v", tc.ignore, rec)
			}
			runGeneratedTests(t, dir)
		})
	}
}

func TestAliasMatchesPathBaseDifferentPackage(t *testing.T) {
	for _, alias := range []string{"setter", "ext"} {
		t.Run(alias, func(t *testing.T) {
			dir := t.TempDir()
			src := "package demo\n" +
				"import " + alias + " \"github.com/chenxyzl/gsgen/example/setter\"\n" +
				"type A struct { item *" + alias + ".TestA }\n"
			if err := os.WriteFile(filepath.Join(dir, "a.model.go"), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			Gen(dir, []string{".model.go"}, true, false, nil, []string{"github.com/chenxyzl/gsgen/example/setter.TestA"})
			gen, err := os.ReadFile(filepath.Join(dir, "a.model.gen.go"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(gen), alias+" \"github.com/chenxyzl/gsgen/example/setter\"") {
				t.Fatalf("missing explicit alias import:\n%s", gen)
			}
			runGeneratedTests(t, dir)
		})
	}
}

func TestAutoAliasAvoidsTopLevelNames(t *testing.T) {
	dir := t.TempDir()
	src := "package demo\n" +
		"import fmt \"github.com/chenxyzl/gsgen/example/common\"\n" +
		"type gsgenpkg0 int\n" +
		"type gsgenpkg1 struct{}\n" +
		"var gsgenpkg2 = 1\n" +
		"const gsgenpkg3 = 1\n" +
		"func gsgenpkg4() {}\n" +
		"type A struct { item *fmt.Common }\n"
	if err := os.WriteFile(filepath.Join(dir, "a.model.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.go"), []byte("package demo\ntype gsgenpkg5 int\n"), 0600); err != nil {
		t.Fatal(err)
	}
	Gen(dir, []string{".model.go"}, true, false, nil, []string{"github.com/chenxyzl/gsgen/example/common.Common"})
	gen, err := os.ReadFile(filepath.Join(dir, "a.model.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gen), "gsgenpkg6 \"github.com/chenxyzl/gsgen/example/common\"") {
		t.Fatalf("expected gsgenpkg6 alias:\n%s", gen)
	}
	runGeneratedTests(t, dir)
}

func TestUnresolvedDefaultPackageRejected(t *testing.T) {
	for _, ignore := range []string{
		"github.com/chenxyzl/gsgen/example/setter.TestA",
		"getter.TestA",
		"notgetter.TestA",
		"setter.TestA",
	} {
		t.Run(ignore, func(t *testing.T) {
			dir := t.TempDir()
			src := "package demo\n" +
				"import \"github.com/chenxyzl/gsgen/example/setter\"\n" +
				"type A struct { item *getter.TestA }\n"
			if err := os.WriteFile(filepath.Join(dir, "a.model.go"), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				r := recover()
				if r == nil || !strings.Contains(fmt.Sprint(r), "显式别名") {
					t.Fatalf("expected explicit alias diagnostic, got %v", r)
				}
				for _, name := range []string{"a.model.gen.go", "a.model.bson.go"} {
					if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
						t.Fatalf("unexpected output %s", name)
					}
				}
			}()
			Gen(dir, []string{".model.go"}, true, false, nil, []string{ignore})
		})
	}
}

func TestExplicitImportPriority(t *testing.T) {
	const explicit = `setter "github.com/chenxyzl/gsgen/example/nest"`
	const inferred = `"github.com/chenxyzl/gsgen/example/setter"`
	for _, imports := range []string{explicit + "\n" + inferred, inferred + "\n" + explicit} {
		for _, ignore := range []string{"setter.TestA", "github.com/chenxyzl/gsgen/example/nest.TestA"} {
			dir := t.TempDir()
			src := "package probe\nimport (\n" + imports + "\n)\nvar _ getter.TestA\ntype A struct{item *setter.TestA}"
			if err := os.WriteFile(filepath.Join(dir, "a.model.go"), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			Gen(dir, []string{".model.go"}, true, false, nil, []string{ignore})
			runGeneratedTests(t, dir)
		}
	}
}

func TestFixedImportConflicts(t *testing.T) {
	for _, bson := range []bool{false, true} {
		dir := t.TempDir()
		src := "package probe\ntype gsmodel int\ntype A struct{x int}"
		if bson {
			src = "package probe\nimport \"github.com/chenxyzl/gsgen/gsmodel\"\ntype bson int\ntype A struct{gsmodel.DirtyModel `bson:\"-\"`;x int `bson:\"x\"`}"
		}
		src += "\ntype fmt int\ntype json int"
		if err := os.WriteFile(filepath.Join(dir, "a.model.go"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		Gen(dir, []string{".model.go"}, true, bson, nil, nil)
		runGeneratedTests(t, dir)
	}
}

func TestPackageImportReservations(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.model.go", `package probe
import fmt "github.com/chenxyzl/gsgen/example/common"
type A struct{item *fmt.Common}`)
	write("other_test.go", "package probe\ntype gsgenpkg0 int")
	write("other.gen.go", "package probe\ntype gsgenpkg1 int")
	write("other.bson.go", "package probe\ntype gsgenpkg2 int")
	write("external_test.go", "package probe_test\ntype gsgenpkg3 int")
	for _, want := range []string{"gsgenpkg3", "gsgenpkg3", "gsgenpkg4"} {
		if want == "gsgenpkg4" {
			write("extra.go", "package probe\ntype gsgenpkg3 int")
		}
		Gen(dir, []string{".model.go"}, true, false, nil, []string{"common.Common"})
		data, err := os.ReadFile(filepath.Join(dir, "a.model.gen.go"))
		if err != nil || !strings.Contains(string(data), want+` "github.com/chenxyzl/gsgen/example/common"`) {
			t.Fatalf("want %s, err %v\n%s", want, err, data)
		}
		runGeneratedTests(t, dir)
	}
}

func TestDirtyFieldNameDoesNotShadowDirtyModel(t *testing.T) {
	dir := t.TempDir()
	src := `package probe
import "github.com/chenxyzl/gsgen/gsmodel"
type WithUintDirty struct {
	gsmodel.DirtyModel ` + "`bson:\"-\"`" + `
	dirty uint64 ` + "`bson:\"dirty\"`" + `
	name  string ` + "`bson:\"name\"`" + `
}
type WithBoolDirty struct {
	gsmodel.DirtyModel ` + "`bson:\"-\"`" + `
	dirty bool ` + "`bson:\"dirty\"`" + `
	child *WithUintDirty ` + "`bson:\"child,omitempty\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dir, "dirty.model.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	Gen(dir, []string{".model.go"}, true, true, nil, nil)
	testSrc := `package probe
import (
	"reflect"
	"testing"
	"go.mongodb.org/mongo-driver/bson"
)
func TestDirtyFieldBehavior(t *testing.T) {
	m := new(WithUintDirty)
	m.SetName("alice")
	delta := bson.M{}
	m.BuildBson(delta, "")
	if !reflect.DeepEqual(delta, bson.M{"$set": bson.M{"name": "alice"}}) {
		t.Fatalf("unexpected delta after SetName: %#v", delta)
	}
	m.SetDirty(3)
	if m.GetDirty() != 3 {
		t.Fatalf("GetDirty = %d", m.GetDirty())
	}
	m.CleanDirty()
	delta = bson.M{}
	m.BuildBson(delta, "")
	if len(delta) != 0 || m.IsDirty() {
		t.Fatalf("stale delta after CleanDirty: %#v", delta)
	}

	b := new(WithBoolDirty)
	b.SetDirty(true)
	b.SetChild(m)
	b.CleanDirty()
	m.SetDirty(7)
	delta = bson.M{}
	b.BuildBson(delta, "")
	if !reflect.DeepEqual(delta, bson.M{"$set": bson.M{"child.dirty": uint64(7)}}) {
		t.Fatalf("nested dirty delta = %#v", delta)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "dirty_test.go"), []byte(testSrc), 0600); err != nil {
		t.Fatal(err)
	}
	runGeneratedTests(t, dir)
}

func TestShadowedParamAndReceiverTypes(t *testing.T) {
	for _, bsonMode := range []bool{false, true} {
		name := "plain"
		if bsonMode {
			name = "bson"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var src string
			if bsonMode {
				src = `package probe
import "github.com/chenxyzl/gsgen/gsmodel"
type gsgens0 int
type gsgendata0 int
type s struct {
	gsmodel.DirtyModel ` + "`bson:\"-\"`" + `
	x int ` + "`bson:\"x\"`" + `
}
type data struct {
	gsmodel.DirtyModel ` + "`bson:\"-\"`" + `
	y string ` + "`bson:\"y\"`" + `
}
type Host struct {
	gsmodel.DirtyModel ` + "`bson:\"-\"`" + `
	a *s ` + "`bson:\"a,omitempty\"`" + `
	b *data ` + "`bson:\"b,omitempty\"`" + `
}
`
			} else {
				src = `package probe
type gsgens0 int
type gsgendata0 int
type s struct { x int }
type data struct { y string }
type Host struct {
	a *s
	b *data
}
`
			}
			if err := os.WriteFile(filepath.Join(dir, "shadow.model.go"), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			Gen(dir, []string{".model.go"}, true, bsonMode, nil, nil)
			testSrc := `package probe
import "testing"
func TestShadowedRoundTrip(t *testing.T) {
	h := new(Host)
	a := new(s)
	a.SetX(5)
	b := new(data)
	b.SetY("ok")
	h.SetA(a)
	h.SetB(b)
	c, err := h.Clone()
	if err != nil || c.GetA().GetX() != 5 || c.GetB().GetY() != "ok" {
		t.Fatalf("clone failed: %v %v", c, err)
	}
}
`
			if err := os.WriteFile(filepath.Join(dir, "shadow_test.go"), []byte(testSrc), 0600); err != nil {
				t.Fatal(err)
			}
			runGeneratedTests(t, dir)
		})
	}
}
