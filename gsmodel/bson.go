package gsmodel

import (
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/bsontype"
)

// 非 nil 的零值容器在 JSON、BSON 和 Clone 中保持为空数组或空文档。
func listData[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func mapData[K MapKey, V any](items map[K]V) map[K]V {
	if items == nil {
		return map[K]V{}
	}
	return items
}

// 先解码临时值，成功后由容器负责更新父子关系和脏标记。
func decodeBSON[T any](kind bsontype.Type, data []byte) (T, error) {
	var value T
	err := bson.UnmarshalValue(kind, data, &value)
	return value, err
}
