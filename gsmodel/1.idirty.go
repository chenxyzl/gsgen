package gsmodel

import (
	"fmt"
	"reflect"

	"go.mongodb.org/mongo-driver/bson"
)

var _ iDirtyModel = (*DirtyModel)(nil)
var _ iDirtyModel = (*DList[int])(nil)
var _ iDirtyModel = (*DMap[int, int])(nil)

// iDirtyModel model接口
type iDirtyModel interface {
	link() *parentLink
	detach()
	attach(parentLink)
	IsDirty() bool
	CleanDirty()
}

// child 只绑定非 nil 指针；用反射同时兼容接口容器中的带类型 nil 和不可比较值类型。
func child(v any) iDirtyModel {
	d, ok := v.(iDirtyModel)
	if !ok {
		return nil
	}
	rv := reflect.ValueOf(d)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return nil
	}
	return d
}

func detachChild(v any) {
	if d := child(v); d != nil {
		d.detach()
	}
}

func swapChild(before, after iDirtyModel, link parentLink) bool {
	if before != nil && before == after {
		return false
	}
	if after != nil {
		after.attach(link)
	}
	if before != nil {
		before.detach()
	}
	return true
}

// MakeBsonKey 构造bson.key
func MakeBsonKey(key any, preKey string) string {
	if k, ok := key.(string); ok {
		if preKey == "" {
			return k
		}
		return preKey + "." + k
	}
	if preKey == "" {
		return fmt.Sprintf("%v", key)
	}
	return fmt.Sprintf("%v.%v", preKey, key)
}

func AddSetDirtyM(m bson.M, k string, v any) {
	if _, ok := m["$set"]; !ok {
		m["$set"] = bson.M{}
	}
	m["$set"].(bson.M)[k] = v
}

func AddUnsetDirtyM(m bson.M, k string) {
	if _, ok := m["$unset"]; !ok {
		m["$unset"] = bson.M{}
	}
	m["$unset"].(bson.M)[k] = ""
}

// IsZero 判断带 omitempty 的标量字段是否应删除。
func IsZero[T comparable](v T) bool {
	var zero T
	return v == zero
}
