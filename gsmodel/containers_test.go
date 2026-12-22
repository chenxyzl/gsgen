package gsmodel

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

type node struct{ DirtyModel }

type legacyNode struct{ DirtyModel }

func TestChildNilFallback(t *testing.T) {
	if child((*legacyNode)(nil)) != nil {
		t.Fatal("nil legacy node accepted")
	}
	n := &legacyNode{}
	if child(n) == nil {
		t.Fatal("non-nil legacy node rejected")
	}
	if child((*node)(nil)) != nil || child(nil) != nil {
		t.Fatal("nil child accepted")
	}
}

func checkDelta(t *testing.T, v interface {
	BuildBson(bson.M, string)
	CleanDirty()
	IsDirty() bool
}, want bson.M) {
	t.Helper()
	got := bson.M{}
	v.BuildBson(got, "x")
	if !reflect.DeepEqual(got, want) || v.IsDirty() != (len(want) > 0) {
		t.Fatalf("dirty=%t got %#v want %#v", v.IsDirty(), got, want)
	}
	v.CleanDirty()
	after := bson.M{}
	v.BuildBson(after, "x")
	if len(after) != 0 || v.IsDirty() {
		t.Fatalf("stale delta %v", after)
	}
}

func TestListReindex(t *testing.T) {
	for _, idx := range []int{0, 1, 2} {
		t.Run(string(rune('0'+idx)), func(t *testing.T) {
			l := NewDList[*node]()
			l.Append(new(node), new(node), new(node))
			l.CleanDirty()
			old := l.Get(idx)
			l.Remove(idx)
			checkDelta(t, l, bson.M{"$set": bson.M{"x": l}})
			old.UpdateDirty(1)
			checkDelta(t, l, bson.M{})
			a, b := l.Get(0), l.Get(1)
			a.UpdateDirty(1)
			b.UpdateDirty(1)
			checkDelta(t, l, bson.M{"$set": bson.M{"x.0": a, "x.1": b}})
			l.Set(0, a)
			checkDelta(t, l, bson.M{})
			l.Set(0, old)
			checkDelta(t, l, bson.M{"$set": bson.M{"x.0": old}})
			a.UpdateDirty(2)
			checkDelta(t, l, bson.M{})
			l.Clean()
			checkDelta(t, l, bson.M{"$set": bson.M{"x": l}})
			l.Append(a, b, old, nil)
			l.CleanDirty()
		})
	}
}

func TestMapLifecycle(t *testing.T) {
	m := NewDMap[int, *node]()
	a, b := new(node), new(node)
	m.Set(3, a)
	m.CleanDirty()
	m.Set(3, a)
	checkDelta(t, m, bson.M{})
	m.Set(3, b)
	checkDelta(t, m, bson.M{"$set": bson.M{"x.3": b}})
	a.UpdateDirty(1)
	checkDelta(t, m, bson.M{})
	m.Remove(3)
	checkDelta(t, m, bson.M{"$unset": bson.M{"x.3": ""}})
	b.UpdateDirty(1)
	checkDelta(t, m, bson.M{})
	m.Set(3, a)
	m.Remove(3)
	m.Set(3, b)
	checkDelta(t, m, bson.M{"$set": bson.M{"x.3": b}})
	m.Clean()
	checkDelta(t, m, bson.M{"$set": bson.M{"x": m}})
	m.Set(4, b)
	m.Set(5, nil)
	m.CleanDirty()
	b.UpdateDirty(1)
	checkDelta(t, m, bson.M{"$set": bson.M{"x.4": b}})
}

func TestOwnershipConflict(t *testing.T) {
	a, b := new(node), new(node)
	l := NewDList[*node]()
	l.Append(a, b)
	l.CleanDirty()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("accepted duplicate owner")
			}
		}()
		l.Set(0, b)
	}()
	a.UpdateDirty(1)
	checkDelta(t, l, bson.M{"$set": bson.M{"x.0": a}})
}

func TestDecodeReleasesChildren(t *testing.T) {
	l := NewDList[*node]()
	m := NewDMap[string, *node]()
	a, b := new(node), new(node)
	l.Append(a)
	m.Set("b", b)
	l.CleanDirty()
	m.CleanDirty()
	if err := json.Unmarshal([]byte("[]"), l); err != nil {
		t.Fatal(err)
	}
	raw, err := bson.Marshal(bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	if err := bson.Unmarshal(raw, m); err != nil {
		t.Fatal(err)
	}
	checkDelta(t, l, bson.M{"$set": bson.M{"x": l}})
	checkDelta(t, m, bson.M{"$set": bson.M{"x": m}})
	l.Append(b)
	m.Set("a", a)
}

func TestScalars(t *testing.T) {
	var l DList[int]
	var m DMap[string, int]
	l.Append(2)
	l.Set(0, 4)
	checkDelta(t, &l, bson.M{"$set": bson.M{"x.0": 4}})
	m.Set("a", 1)
	m.Set("b", 0)
	m.Remove("a")
	checkDelta(t, &m, bson.M{"$set": bson.M{"x.b": 0}, "$unset": bson.M{"x.a": ""}})
	l.Remove(0)
	checkDelta(t, &l, bson.M{"$set": bson.M{"x": &l}})
	if (*DList[int])(nil).IsDirty() || (*DMap[int, int])(nil).IsDirty() {
		t.Fatal("dirty nil")
	}
}

func TestListBSON(t *testing.T) {
	a, d := NewAList[int](), NewDList[int]()
	a.Append(4, 5)
	d.Append(4, 5)
	for _, v := range []any{a, d} {
		kind, data, err := bson.MarshalValue(v)
		if err != nil || kind != bson.TypeArray {
			t.Fatalf("%v %v", kind, err)
		}
		var out AList[int]
		if err := bson.UnmarshalValue(kind, data, &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out.ToList(), []int{4, 5}) {
			t.Fatal(out.ToList())
		}
	}
}

type itemID uint64

func (itemID) String() string { return "display" }

type label string

func TestNamedMapKeys(t *testing.T) {
	m := NewDMap[itemID, *node]()
	n := new(node)
	m.Set(17, n)
	m.CleanDirty()
	n.UpdateDirty(1)
	checkDelta(t, m, bson.M{"$set": bson.M{"x.17": n}})
	m.Remove(17)
	checkDelta(t, m, bson.M{"$unset": bson.M{"x.17": ""}})
	a := NewAMap[label, int]()
	a.Set("k", 1)
	data, err := bson.Marshal(a)
	if err != nil || bson.Raw(data).Lookup("k").Type != bson.TypeInt32 {
		t.Fatalf("named key: %v %v", data, err)
	}
}

func TestRejectCycles(t *testing.T) {
	reject := func(f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatal("cycle accepted")
			}
		}()
		f()
	}
	root := new(node)
	var slot *node
	reject(func() { root.ReplaceChild(&slot, root, 1) })
	if slot != nil || root.IsDirty() {
		t.Fatal("self assignment changed root")
	}

	var list *DList[*DMap[string, *node]]
	root.ReplaceChild(&list, NewDList[*DMap[string, *node]](), 1)
	m := NewDMap[string, *node]()
	list.Append(m)
	old := new(node)
	m.Set("old", old)
	list.CleanDirty()
	root.CleanDirty()
	reject(func() { m.Set("old", root) })
	if root.IsDirty() || m.Get("old") != old {
		t.Fatal("failed replacement changed tree")
	}
	old.UpdateDirty(1)
	if !root.IsDirty() {
		t.Fatal("lost previous child binding")
	}
	self := NewDList[any]()
	reject(func() { self.Append(self) })
	if self.Len() != 0 || self.IsDirty() {
		t.Fatal("self append changed list")
	}
}

type textKey string

func (textKey) MarshalText() ([]byte, error) { return []byte("encoded"), nil }

type customNumber int

func (customNumber) MarshalText() ([]byte, error) { return []byte("encoded"), nil }

func TestMapPathEncoding(t *testing.T) {
	m := NewDMap[textKey, int]()
	m.Set("raw", 1)
	checkDelta(t, m, bson.M{"$set": bson.M{"x.raw": 1}})
	m.Remove("raw")
	checkDelta(t, m, bson.M{"$unset": bson.M{"x.raw": ""}})
	for _, k := range []textKey{"a.b", "$abc", ""} {
		m.Set("safe", 2)
		m.Set(k, 3)
		raw, err := bson.Marshal(m)
		if err != nil || bson.Raw(raw).Lookup(string(k)).Type != bson.TypeInt32 {
			t.Fatalf("key %q: %v %v", k, raw, err)
		}
		checkDelta(t, m, bson.M{"$set": bson.M{"x": m}})
		m.Remove(k)
		checkDelta(t, m, bson.M{"$set": bson.M{"x": m}})
	}
	n := NewDMap[customNumber, int]()
	n.Set(1, 3)
	checkDelta(t, n, bson.M{"$set": bson.M{"x": n}})
}

func BenchmarkRemoveFront(b *testing.B) {
	l := NewDList[*node]()
	for range 10000 {
		l.Append(new(node))
	}
	l.CleanDirty()
	b.ReportAllocs()
	for b.Loop() {
		first := l.Get(0)
		l.Remove(0)
		l.Append(first)
	}
}

func TestListReindexAllocations(t *testing.T) {
	l := NewDList[*node]()
	for range 100 {
		l.Append(new(node))
	}
	l.CleanDirty()
	if allocs := testing.AllocsPerRun(100, func() { first := l.Get(0); l.Remove(0); l.Append(first) }); allocs != 0 {
		t.Fatalf("reindex allocated %v times", allocs)
	}
}

func TestContainerBSONZeroValues(t *testing.T) {
	for _, v := range []any{new(AList[int]), new(DList[int])} {
		kind, raw, err := bson.MarshalValue(v)
		if err != nil || kind != bson.TypeArray || len(raw) != 5 {
			t.Fatalf("%T: %v %v %v", v, kind, raw, err)
		}
	}
	for _, v := range []any{new(AMap[string, int]), new(DMap[string, int])} {
		b, err := bson.Marshal(v)
		if err != nil || len(b) != 5 {
			t.Fatalf("%T: %v %v", v, b, err)
		}
	}
}

func TestMapNullDecode(t *testing.T) {
	var out struct {
		Plain AMap[string, int]   `bson:"a"`
		Dirty DMap[string, *node] `bson:"d"`
		Ptr   *DMap[string, int]  `bson:"ptr"`
	}
	out.Plain.Set("old", 3)
	old := new(node)
	out.Dirty.Set("old", old)
	out.Dirty.CleanDirty()
	out.Ptr = NewDMap[string, int]()
	data, err := bson.Marshal(bson.M{"a": nil, "d": nil, "ptr": nil})
	if err != nil {
		t.Fatal(err)
	}
	if err := bson.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Plain.Len() != 0 || out.Dirty.Len() != 0 || out.Ptr != nil {
		t.Fatalf("null did not clear map fields: %+v", out)
	}
	checkDelta(t, &out.Dirty, bson.M{"$set": bson.M{"x": &out.Dirty}})
	old.UpdateDirty(1)
	if out.Dirty.IsDirty() {
		t.Fatal("old child still bound")
	}
}

func TestEmptyContainerJSON(t *testing.T) {
	for _, tc := range []struct {
		v    any
		want string
	}{
		{new(AList[int]), "[]"}, {new(DList[int]), "[]"}, {new(AMap[string, int]), "{}"}, {new(DMap[string, int]), "{}"},
	} {
		data, err := json.Marshal(tc.v)
		if err != nil || string(data) != tc.want {
			t.Fatalf("%T got %s, %v", tc.v, data, err)
		}
	}
}

func TestListBSONValueReceivers(t *testing.T) {
	a := NewAList[int]()
	a.Append(4, 5)
	d := NewDList[int]()
	d.Append(4, 5)
	for _, v := range []any{*a, *d} {
		kind, data, err := bson.MarshalValue(v)
		if err != nil || kind != bson.TypeArray {
			t.Fatalf("%T: %v %v", v, kind, err)
		}
		raw, err := bson.Marshal(bson.M{"list": v})
		if err != nil || bson.Raw(raw).Lookup("list").Type != bson.TypeArray {
			t.Fatalf("%T nested: %v %v", v, err, raw)
		}
		var out AList[int]
		if err := bson.UnmarshalValue(kind, data, &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out.ToList(), []int{4, 5}) {
			t.Fatalf("%T decoded %v", v, out.ToList())
		}
	}
}

type countingNode struct {
	DirtyModel
	cleans *int
}

func (n *countingNode) CleanDirty() {
	*n.cleans++
	n.DirtyModel.CleanDirty()
}

func TestCleanDirtySkipsCleanChildren(t *testing.T) {
	cleans := 0
	l := NewDList[*countingNode]()
	a, b := &countingNode{cleans: &cleans}, &countingNode{cleans: &cleans}
	l.Append(a, b)
	l.CleanDirty()
	if cleans != 0 {
		t.Fatalf("clean children visited %d times", cleans)
	}
	l.updateDirtyAll()
	l.CleanDirty()
	if cleans != 0 {
		t.Fatalf("dirtyAll visited clean children %d times", cleans)
	}
	a.UpdateDirty(1)
	l.CleanDirty()
	if cleans != 1 {
		t.Fatalf("dirty child visited %d times", cleans)
	}
	m := NewDMap[string, *countingNode]()
	c := &countingNode{cleans: &cleans}
	m.Set("a", c)
	m.CleanDirty()
	m.updateDirtyAll()
	m.CleanDirty()
	if cleans != 1 {
		t.Fatalf("map clean visited clean children")
	}
	c.UpdateDirty(1)
	m.CleanDirty()
	if cleans != 2 {
		t.Fatalf("map dirty child visited %d times", cleans)
	}
}

func TestDMapReusesEntries(t *testing.T) {
	m := NewDMap[int, *node]()
	a, b := new(node), new(node)
	m.Set(1, a)
	allocs := testing.AllocsPerRun(50, func() {
		m.Set(1, b)
		m.Set(1, a)
	})
	if allocs != 0 {
		t.Fatalf("replacing child allocated %v times", allocs)
	}
}

func TestMakeBsonKey(t *testing.T) {
	if got := MakeBsonKey("x", ""); got != "x" {
		t.Fatal(got)
	}
	if got := MakeBsonKey("x", "a.b"); got != "a.b.x" {
		t.Fatal(got)
	}
	if got := MakeBsonKey(12, "a"); got != "a.12" {
		t.Fatal(got)
	}
}

type childIface interface {
	IsDirty() bool
}

type valueExtra struct {
	*DirtyModel
	Data []int
}

type comparableValue struct {
	*DirtyModel
}

func TestChildBoundaries(t *testing.T) {
	var nilNode *node
	if child(nilNode) != nil || child(any(nilNode)) != nil {
		t.Fatal("typed nil pointer accepted")
	}
	var iface childIface = nilNode
	if child(iface) != nil {
		t.Fatal("typed nil interface value accepted")
	}
	// 接口容器中的 typed nil 应被当作普通 nil 值保存，不绑定父节点
	l := NewDList[any]()
	l.Append(nilNode)
	if l.Len() != 1 || !l.IsDirty() {
		t.Fatalf("append typed nil failed: len=%d dirty=%t", l.Len(), l.IsDirty())
	}
	l.Remove(0)
	m := NewDMap[string, any]()
	m.Set("k", nilNode)
	if m.Len() != 1 || !m.IsDirty() {
		t.Fatalf("set typed nil failed")
	}
	m.Remove("k")

	// 不可比较的值类型不参与绑定，也不会触发接口比较 panic
	ev := valueExtra{DirtyModel: new(DirtyModel), Data: []int{1}}
	lv := NewDList[valueExtra]()
	lv.Append(ev)
	lv.Set(0, ev)
	mv := NewDMap[string, valueExtra]()
	mv.Set("k", ev)
	mv.Remove("k")

	// 可比较的值类型也不绑定，保持与旧 reflect 边界一致
	cv := comparableValue{DirtyModel: new(DirtyModel)}
	lc := NewDList[comparableValue]()
	lc.Append(cv)
	mc := NewDMap[string, comparableValue]()
	mc.Set("k", cv)

	// 指向不可比较结构体的指针仍可正常绑定和传播
	p := &valueExtra{DirtyModel: new(DirtyModel), Data: []int{1}}
	lp := NewDList[*valueExtra]()
	lp.Append(p)
	lp.CleanDirty()
	p.UpdateDirty(1)
	got := bson.M{}
	lp.BuildBson(got, "x")
	if !reflect.DeepEqual(got, bson.M{"$set": bson.M{"x.0": p}}) {
		t.Fatalf("pointer child delta=%v", got)
	}
}

func TestDMapFailedBindLeavesNoState(t *testing.T) {
	owner := NewDList[*node]()
	n := new(node)
	owner.Append(n)
	m := NewDMap[int, *node]()
	for k := range 1000 {
		func(k int) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected bind panic")
				}
			}()
			m.Set(k, n)
		}(k)
	}
	if m.Len() != 0 || m.IsDirty() {
		t.Fatalf("failed bind changed map: len=%d dirty=%t", m.Len(), m.IsDirty())
	}
	m.Clean()
	if m.Len() != 0 || m.IsDirty() {
		t.Fatal("clean after failed binds failed")
	}
	// 已有键替换失败时保留原值与绑定
	m2 := NewDMap[int, *node]()
	a := new(node)
	m2.Set(1, a)
	m2.CleanDirty()
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		m2.Set(1, n)
	}()
	if !panicked {
		t.Fatal("expected failed replace panic")
	}
	if m2.Len() != 1 || m2.Get(1) != a || m2.IsDirty() {
		t.Fatalf("failed replace corrupted state: len=%d dirty=%t", m2.Len(), m2.IsDirty())
	}
	a.UpdateDirty(1)
	got := bson.M{}
	m2.BuildBson(got, "x")
	if !reflect.DeepEqual(got, bson.M{"$set": bson.M{"x.1": a}}) {
		t.Fatalf("old binding lost: %v", got)
	}
}

func BenchmarkDMapFresh(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		m := NewDMap[int, *node]()
		for j := range 1000 {
			m.Set(j, new(node))
		}
		m.CleanDirty()
	}
}

func BenchmarkDMapHot(b *testing.B) {
	m := NewDMap[int, *node]()
	a, c := new(node), new(node)
	b.ReportAllocs()
	for b.Loop() {
		m.Set(0, a)
		m.Set(0, c)
	}
}

func TestZeroValueContainers(t *testing.T) {
	var am AMap[string, int]
	am.Set("a", 1)
	if am.Get("a") != 1 || am.Len() != 1 {
		t.Fatalf("zero AMap failed: %+v", am)
	}
	am.Remove("a")
	if am.Len() != 0 {
		t.Fatalf("zero AMap remove failed: %+v", am)
	}

	amPtr := new(AMap[string, int])
	amPtr.Set("b", 2)
	if amPtr.Get("b") != 2 {
		t.Fatalf("new(AMap) failed: %+v", amPtr)
	}

	var dm DMap[string, int]
	dm.Set("a", 1)
	var al AList[int]
	al.Append(1)
	var dl DList[int]
	dl.Append(1)
	if dm.Get("a") != 1 || al.Get(0) != 1 || dl.Get(0) != 1 {
		t.Fatal("zero value container failed")
	}
}

func TestNilStringersAndNegativeIndex(t *testing.T) {
	if (*AList[int])(nil).String() != "<nil>" ||
		(*DList[int])(nil).String() != "<nil>" ||
		(*AMap[string, int])(nil).String() != "<nil>" ||
		(*DMap[string, int])(nil).String() != "<nil>" {
		t.Fatal("nil container String() mismatch")
	}
	expectOutOfRange := func(name string, fn func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil || !strings.Contains(fmt.Sprint(r), "out of range") {
				t.Fatalf("%s: want out of range panic, got %v", name, r)
			}
		}()
		fn()
	}
	al := NewAList[int]()
	al.Append(1)
	dl := NewDList[int]()
	dl.Append(1)
	expectOutOfRange("AList.Get(-1)", func() { _ = al.Get(-1) })
	expectOutOfRange("AList.Remove(-1)", func() { al.Remove(-1) })
	expectOutOfRange("DList.Get(-1)", func() { _ = dl.Get(-1) })
	expectOutOfRange("DList.Remove(-1)", func() { dl.Remove(-1) })
}

func TestFailedDecodePreservesState(t *testing.T) {
	l := NewDList[*node]()
	a := new(node)
	l.Append(a)
	l.CleanDirty()

	kind, data, err := bson.MarshalValue("not-an-array")
	if err != nil {
		t.Fatal(err)
	}
	if err := bson.UnmarshalValue(kind, data, l); err == nil {
		t.Fatal("expected error decoding string into DList")
	}
	if err := json.Unmarshal([]byte(`"not-an-array"`), l); err == nil {
		t.Fatal("expected json error for DList")
	}
	if l.Len() != 1 || l.Get(0) != a || l.IsDirty() {
		t.Fatalf("failed decode corrupted DList: len=%d dirty=%v", l.Len(), l.IsDirty())
	}
	a.UpdateDirty(1)
	checkDelta(t, l, bson.M{"$set": bson.M{"x.0": a}})

	m := NewDMap[string, *node]()
	b := new(node)
	m.Set("k", b)
	m.CleanDirty()
	if err := bson.UnmarshalValue(kind, data, m); err == nil {
		t.Fatal("expected error decoding string into DMap")
	}
	if err := json.Unmarshal([]byte(`"not-a-map"`), m); err == nil {
		t.Fatal("expected json error for DMap")
	}
	if m.Len() != 1 || m.Get("k") != b || m.IsDirty() {
		t.Fatalf("failed decode corrupted DMap: len=%d dirty=%v", m.Len(), m.IsDirty())
	}
	b.UpdateDirty(1)
	checkDelta(t, m, bson.M{"$set": bson.M{"x.k": b}})
}
