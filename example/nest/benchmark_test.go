package nest

import (
	"testing"

	"github.com/chenxyzl/gsgen/gsmodel"
	"go.mongodb.org/mongo-driver/bson"
)

func BenchmarkReplaceChild(b *testing.B) {
	root := new(TestC)
	a, c := new(TestB), new(TestB)
	b.ReportAllocs()
	for b.Loop() {
		root.SetB(a)
		root.SetB(c)
	}
}

func BenchmarkNestedDirty(b *testing.B) {
	root := new(TestC)
	root.SetB(new(TestB))
	leaf := new(TestA)
	root.GetB().SetBb(leaf)
	root.CleanDirty()
	b.ReportAllocs()
	for b.Loop() {
		leaf.SetCcc("updated")
		root.CleanDirty()
	}
}

func BenchmarkNestedBuildBson(b *testing.B) {
	root := new(TestC)
	root.SetB(new(TestB))
	leaf := new(TestA)
	root.GetB().SetBb(leaf)
	b.ReportAllocs()
	for b.Loop() {
		leaf.SetCcc("updated")
		m := bson.M{}
		root.BuildBson(m, "")
		root.CleanDirty()
	}
}

func BenchmarkMarshalNested(b *testing.B) {
	root := new(TestC)
	root.SetB(new(TestB))
	root.GetB().SetBb(new(TestA))
	root.GetB().SetCc(gsmodel.NewDList[*TestA]())
	root.GetB().GetCc().Append(new(TestA))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := bson.Marshal(root); err != nil {
			b.Fatal(err)
		}
	}
}
