package nest

import (
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestNestedSetterMask(t *testing.T) {
	root := new(TestC)
	root.SetB(new(TestB))
	root.GetB().SetBb(new(TestA))
	root.CleanDirty()
	root.GetB().GetBb().SetCcc("changed")
	delta := bson.M{}
	root.BuildBson(delta, "")
	want := bson.M{"$set": bson.M{"b.bb.ccc": "changed"}}
	if !reflect.DeepEqual(delta, want) {
		t.Fatalf("delta = %#v, want %#v", delta, want)
	}
}

func TestOmitNilChildren(t *testing.T) {
	root := new(TestC)
	root.SetB(new(TestB))
	data, err := bson.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	doc := bson.Raw(data)
	for _, key := range []string{"bb", "cc", "dd"} {
		if _, err := doc.LookupErr("b", key); err == nil {
			t.Errorf("unexpected b.%s", key)
		}
	}
	if _, err := doc.LookupErr("b", "aa"); err != nil {
		t.Fatal("missing zero-valued scalar", err)
	}
}
