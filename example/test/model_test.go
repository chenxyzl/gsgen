package test

import (
	"encoding/json"
	"reflect"
	"testing"

	model "github.com/chenxyzl/gsgen/example/bson"
	"github.com/chenxyzl/gsgen/example/common"
	"github.com/chenxyzl/gsgen/example/nest"
	plain "github.com/chenxyzl/gsgen/example/setter"
	"github.com/chenxyzl/gsgen/example/with_ignore"
	"github.com/chenxyzl/gsgen/gsmodel"
	"go.mongodb.org/mongo-driver/bson"
)

type tracked interface {
	BuildBson(bson.M, string)
	CleanDirty()
	IsDirty() bool
}

func delta(t *testing.T, obj tracked, want bson.M) {
	t.Helper()
	for range 2 {
		got := bson.M{}
		obj.BuildBson(got, "")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("delta = %#v, want %#v", got, want)
		}
		if _, err := bson.Marshal(got); err != nil {
			t.Fatal(err)
		}
	}
	obj.CleanDirty()
	got := bson.M{}
	obj.BuildBson(got, "")
	if obj.IsDirty() || len(got) != 0 {
		t.Fatalf("after clean: %#v", got)
	}
}

func TestReplacementAndPropagation(t *testing.T) {
	r := new(nest.TestC)
	b := new(nest.TestB)
	r.SetB(b)
	delta(t, r, bson.M{"$set": bson.M{"b": b}})
	r.SetB(b)
	delta(t, r, bson.M{})
	a := new(nest.TestA)
	b.SetBb(a)
	a.SetCcc("first")
	delta(t, r, bson.M{"$set": bson.M{"b.bb": a}})
	a.SetCcc("next")
	b.SetAa("other")
	delta(t, r, bson.M{"$set": bson.M{"b.bb.ccc": "next", "b.aa": "other"}})
	b.SetBb(nil)
	delta(t, r, bson.M{"$unset": bson.M{"b.bb": ""}})
	a.SetCcc("detached")
	delta(t, r, bson.M{})
	other := new(nest.TestB)
	other.SetBb(a)
	other.CleanDirty()
	r.SetB(other)
	delta(t, r, bson.M{"$set": bson.M{"b": other}})
	b.SetAa("detached")
	delta(t, r, bson.M{})
}

func TestMissingNullAndIgnored(t *testing.T) {
	r := new(model.TestA)
	data, err := bson.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"cc", "dd"} {
		if v := bson.Raw(data).Lookup(k); v.Type != bson.TypeNull {
			t.Fatalf("%s = %v", k, v)
		}
	}
	r.SetIgnoreMe(42)
	if !r.IsDirty() {
		t.Fatal("ignored field should still mark model dirty")
	}
	delta(t, r, bson.M{})
	r.SetCc(nil)
	delta(t, r, bson.M{"$set": bson.M{"cc": nil}})
	l := gsmodel.NewDList[int]()
	r.SetCc(l)
	delta(t, r, bson.M{"$set": bson.M{"cc": l}})
	l.Append(7)
	delta(t, r, bson.M{"$set": bson.M{"cc.0": 7}})
}

func TestRoundTripAndClone(t *testing.T) {
	r := new(nest.TestC)
	l := gsmodel.NewDList[*nest.TestB]()
	b := new(nest.TestB)
	b.SetAa("before")
	l.Append(b)
	r.SetC(l)
	d := gsmodel.NewDMap[string, *nest.TestB]()
	d.Set("x", new(nest.TestB))
	r.SetD(d)
	r.CleanDirty()
	for _, format := range []string{"bson", "json", "clone"} {
		t.Run(format, func(t *testing.T) {
			got := new(nest.TestC)
			var err error
			switch format {
			case "bson":
				data, e := bson.Marshal(r)
				if e != nil {
					t.Fatal(e)
				}
				raw := bson.Raw(data)
				if raw.Lookup("c").Type != bson.TypeArray || raw.Lookup("d").Type != bson.TypeEmbeddedDocument {
					t.Fatal(raw)
				}
				err = bson.Unmarshal(data, got)
			case "json":
				data, e := json.Marshal(r)
				if e != nil {
					t.Fatal(e)
				}
				err = json.Unmarshal(data, got)
			case "clone":
				got, err = r.Clone()
			}
			if err != nil {
				t.Fatal(err)
			}
			got.CleanDirty()
			x := got.GetC().Get(0)
			y := got.GetD().Get("x")
			if x.GetAa() != "before" || y == nil {
				t.Fatal("round trip lost children")
			}
			x.SetAa("after")
			y.SetAa("map")
			delta(t, got, bson.M{"$set": bson.M{"c.0": x, "d.x": y}})
			if b.GetAa() != "before" || r.IsDirty() {
				t.Fatal("shared child")
			}
		})
	}
}

func TestCrossPackageChild(t *testing.T) {
	a, b := new(with_ignore.TestA), new(with_ignore.TestA)
	child := new(common.Common)
	a.SetIg(child)
	delta(t, a, bson.M{"$set": bson.M{"ig": child}})
	a.SetIg(nil)
	delta(t, a, bson.M{"$set": bson.M{"ig": nil}})
	b.SetIg(child)
	delta(t, b, bson.M{"$set": bson.M{"ig": child}})
}

func TestPlainModelClone(t *testing.T) {
	r := new(plain.TestA)
	l := gsmodel.NewAList[int]()
	l.Append(3)
	m := gsmodel.NewAMap[string, *plain.TestA]()
	m.Set("child", new(plain.TestA))
	r.SetCc(l)
	r.SetDd(m)
	c, err := r.Clone()
	if err != nil {
		t.Fatal(err)
	}
	c.GetCc().Set(0, 4)
	if l.Get(0) != 3 || c.GetDd().Get("child") == nil || c.GetDd().Get("child") == m.Get("child") {
		t.Fatal("clone did not isolate containers")
	}
}

func TestContainerReplacement(t *testing.T) {
	r := new(nest.TestC)
	l := gsmodel.NewDList[*nest.TestB]()
	r.SetC(l)
	r.CleanDirty()
	next := gsmodel.NewDList[*nest.TestB]()
	r.SetC(next)
	delta(t, r, bson.M{"$set": bson.M{"c": next}})
	l.Append(new(nest.TestB))
	delta(t, r, bson.M{})
	r.SetC(l)
	delta(t, r, bson.M{"$set": bson.M{"c": l}})
}

func TestBSONNilContexts(t *testing.T) {
	for _, v := range []any{
		(*nest.TestA)(nil), (*gsmodel.AMap[string, int])(nil), (*gsmodel.DMap[string, int])(nil),
		(*gsmodel.AList[int])(nil), (*gsmodel.DList[int])(nil),
	} {
		if _, err := bson.Marshal(v); err == nil {
			t.Errorf("%T: nil accepted as a document", v)
		}
		kind, data, err := bson.MarshalValue(v)
		if err != nil || kind != bson.TypeNull || len(data) != 0 {
			t.Errorf("%T: %v %v %v", v, kind, data, err)
		}
		raw, err := bson.Marshal(bson.M{"field": v, "list": bson.A{v}})
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range [][]string{{"field"}, {"list", "0"}} {
			if got := bson.Raw(raw).Lookup(path...); got.Type != bson.TypeNull {
				t.Errorf("%T %v: %v", v, path, got)
			}
		}
		j, err := json.Marshal(v)
		if err != nil || string(j) != "null" {
			t.Errorf("%T JSON: %s %v", v, j, err)
		}
	}
}

func TestBSONDocumentAndValue(t *testing.T) {
	r := new(nest.TestA)
	r.SetCcc("hello")
	a := gsmodel.NewAMap[string, string]()
	d := gsmodel.NewDMap[string, string]()
	a.Set("ccc", "hello")
	d.Set("ccc", "hello")
	for _, v := range []any{r, *r, a, *a, d, *d} {
		raw, err := bson.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		kind, value, err := bson.MarshalValue(v)
		if err != nil || kind != bson.TypeEmbeddedDocument {
			t.Fatalf("%T: %v %v", v, kind, err)
		}
		for _, doc := range []bson.Raw{raw, value} {
			if s, ok := doc.Lookup("ccc").StringValueOK(); !ok || s != "hello" {
				t.Fatalf("%T: %v", v, doc)
			}
		}
	}
}

func TestClonePreservesEmptyContainers(t *testing.T) {
	d := new(model.TestA)
	d.SetCc(new(gsmodel.DList[int]))
	d.SetDd(new(gsmodel.DMap[string, *model.TestA]))
	cloned, err := d.Clone()
	if err != nil || cloned.GetCc() == nil || cloned.GetDd() == nil {
		t.Fatalf("dirty clone lost empty containers: %v", err)
	}
	cloned.CleanDirty()
	cloned.GetCc().Append(7)
	delta(t, cloned, bson.M{"$set": bson.M{"cc.0": 7}})
	a := new(plain.TestA)
	a.SetCc(new(gsmodel.AList[int]))
	a.SetDd(new(gsmodel.AMap[string, *plain.TestA]))
	copy, err := a.Clone()
	if err != nil || copy.GetCc() == nil || copy.GetDd() == nil {
		t.Fatalf("plain clone lost empty containers: %v", err)
	}
	copy.GetDd().Set("x", new(plain.TestA))
	if d.GetCc().Len() != 0 || a.GetDd().Len() != 0 {
		t.Fatal("clone shares containers")
	}
}

func TestNilGeneratedModelChild(t *testing.T) {
	l := gsmodel.NewDList[*nest.TestA]()
	l.Append(nil)
	if l.Len() != 1 || !l.IsDirty() {
		t.Fatalf("nil child changed list: len=%d dirty=%t", l.Len(), l.IsDirty())
	}
	l.CleanDirty()
	if l.IsDirty() {
		t.Fatal("list still dirty after clean")
	}
	m := gsmodel.NewDMap[string, *nest.TestA]()
	m.Set("k", nil)
	if m.Len() != 1 || !m.IsDirty() {
		t.Fatalf("nil child changed map")
	}
}

func TestCleanDirtyRepeatedSameFieldFromRoot(t *testing.T) {
	root := new(nest.TestC)
	root.SetB(new(nest.TestB))
	leaf := new(nest.TestA)
	root.GetB().SetBb(leaf)
	root.CleanDirty()
	leaf.SetCcc("a")
	root.CleanDirty()
	leaf.SetCcc("b")
	delta := bson.M{}
	root.BuildBson(delta, "")
	want := bson.M{"$set": bson.M{"b.bb.ccc": "b"}}
	if !reflect.DeepEqual(delta, want) {
		t.Fatalf("delta=%#v want=%#v", delta, want)
	}
}

func TestNilCloneAndString(t *testing.T) {
	var dc *nest.TestC
	if cloned, err := dc.Clone(); err != nil || cloned != nil {
		t.Fatalf("nil dirty clone = %v, %v", cloned, err)
	}
	var pc *plain.TestA
	if cloned, err := pc.Clone(); err != nil || cloned != nil {
		t.Fatalf("nil plain clone = %v, %v", cloned, err)
	}
	if (*nest.TestA)(nil).String() != "<nil>" || (*plain.TestA)(nil).String() != "<nil>" {
		t.Fatal("nil model String() mismatch")
	}
}

func TestJSONValueAndNilMarshal(t *testing.T) {
	d := new(nest.TestA)
	d.SetCcc("hello")
	ptrBytes, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	valBytes, err := json.Marshal(*d)
	if err != nil || string(valBytes) != string(ptrBytes) {
		t.Fatalf("dirty value json = %s (%v), want %s", valBytes, err, ptrBytes)
	}
	nilBytes, err := json.Marshal((*nest.TestA)(nil))
	if err != nil || string(nilBytes) != "null" {
		t.Fatalf("dirty nil json = %s (%v)", nilBytes, err)
	}

	p := new(plain.TestA)
	l := gsmodel.NewAList[int]()
	l.Append(9)
	p.SetCc(l)
	pPtr, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	pVal, err := json.Marshal(*p)
	if err != nil || string(pVal) != string(pPtr) {
		t.Fatalf("plain value json = %s (%v), want %s", pVal, err, pPtr)
	}
	pNil, err := json.Marshal((*plain.TestA)(nil))
	if err != nil || string(pNil) != "null" {
		t.Fatalf("plain nil json = %s (%v)", pNil, err)
	}
}
