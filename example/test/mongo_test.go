package test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/chenxyzl/gsgen/example/nest"
	"github.com/chenxyzl/gsgen/gsmodel"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestMongoUpdates(t *testing.T) {
	uri := os.Getenv("GSGEN_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set GSGEN_TEST_MONGO_URI to run MongoDB integration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	col := client.Database("gsgen_test").Collection("models_" + primitive.NewObjectID().Hex())
	r := new(nest.TestC)
	r.SetId(1)
	b := new(nest.TestB)
	b.SetAa("old")
	b.SetBb(new(nest.TestA))
	r.SetB(b)
	l := gsmodel.NewDList[*nest.TestB]()
	l.Append(new(nest.TestB), new(nest.TestB))
	r.SetC(l)
	items := gsmodel.NewDMap[string, *nest.TestB]()
	items.Set("kept", new(nest.TestB))
	r.SetD(items)
	if _, err := col.InsertOne(ctx, r); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := col.Drop(cleanup); err != nil {
			t.Error(err)
		}
	}()
	r.CleanDirty()
	filter := bson.M{"_id": 1}
	save := func() {
		t.Helper()
		m := bson.M{}
		r.BuildBson(m, "")
		result, err := col.UpdateOne(ctx, filter, m)
		if err != nil {
			t.Fatal(err)
		}
		if result.MatchedCount != 1 {
			t.Fatal(result)
		}
		r.CleanDirty()
	}
	r.SetB(new(nest.TestB))
	l.Remove(0)
	items.Set("a.b", new(nest.TestB))
	save()
	l.Get(0).SetAa("moved")
	items.Get("a.b").SetAa("literal")
	save()
	var read nest.TestC
	if err := col.FindOne(ctx, filter).Decode(&read); err != nil {
		t.Fatal(err)
	}
	if read.GetB() == nil || read.GetB().GetBb() != nil || read.GetB().GetAa() != "" || read.GetC().Len() != 1 || read.GetC().Get(0).GetAa() != "moved" {
		t.Fatal(&read)
	}
	stored := read.GetD()
	if stored.Len() != 2 || stored.Get("a.b") == nil || stored.Get("a.b").GetAa() != "literal" || stored.Get("kept") == nil {
		t.Fatal("literal map key did not round trip")
	}
	items.Remove("a.b")
	save()
	var final nest.TestC
	if err := col.FindOne(ctx, filter).Decode(&final); err != nil {
		t.Fatal(err)
	}
	if final.GetD().Len() != 1 || final.GetD().Get("kept") == nil {
		t.Fatal("removing a literal key changed other entries")
	}
}
