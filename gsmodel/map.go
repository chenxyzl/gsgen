package gsmodel

import (
	"encoding/json"
	"fmt"
	"maps"

	"go.mongodb.org/mongo-driver/bson/bsontype"
)

// MapKey 支持整数和字符串，以及底层类型为这些类型的自定义键。
type MapKey interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~string
}

// AMap ----------------------------------AMap-------------------------------------
// AMap map的包装
// @K key的类型
// @V value的类型
type AMap[K MapKey, V any] struct {
	data map[K]V `bson:"map"`
}

func NewAMap[K MapKey, V any]() *AMap[K, V] {
	ret := &AMap[K, V]{}
	ret.init()
	return ret
}
func (s *AMap[K, V]) init() {
	s.data = make(map[K]V)
}

// Len 长度
func (s *AMap[K, V]) Len() int {
	if s == nil {
		return 0
	}
	return len(s.data)
}

// Clean 重置清空list
func (s *AMap[K, V]) Clean() {
	if s == nil {
		return
	}
	s.data = make(map[K]V)
}

// Get 设置值
func (s *AMap[K, V]) Get(k K) V {
	if s == nil {
		panic("map is nil")
	}
	return s.data[k]
}

// Set 设置新值
func (s *AMap[K, V]) Set(k K, v V) {
	if s == nil {
		panic("map is nil")
	}
	if s.data == nil {
		s.init()
	}
	s.data[k] = v
}

// Remove 删除
func (s *AMap[K, V]) Remove(k K) {
	if s == nil {
		panic("map is nil")
	}
	if _, ok := s.data[k]; !ok {
		return
	}
	delete(s.data, k)
}

// Range 遍历
func (s *AMap[K, V]) Range(f func(K, V) bool) {
	if s == nil {
		panic("map is nil")
	}
	if f == nil {
		return
	}
	for k, v := range s.data {
		if _continue := f(k, v); !_continue {
			break
		}
	}
}

// String toString
func (s *AMap[K, V]) String() string {
	if s == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%v", s.data)
}

// MarshalJSON json序列化
func (s AMap[K, V]) MarshalJSON() ([]byte, error) {
	return json.Marshal(mapData(s.data))
}

// UnmarshalJSON json反序列化
func (s *AMap[K, V]) UnmarshalJSON(data []byte) error {
	var m map[K]V
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	s.init()
	for k, v := range m {
		s.Set(k, v)
	}
	return nil
}

// ProxyBSON 将映射交给驱动，兼容顶层文档及嵌套的 null。
func (s AMap[K, V]) ProxyBSON() (any, error) {
	return mapData(s.data), nil
}

func (s *AMap[K, V]) UnmarshalBSON(data []byte) error {
	return s.UnmarshalBSONValue(bsontype.EmbeddedDocument, data)
}

func (s *AMap[K, V]) UnmarshalBSONValue(kind bsontype.Type, data []byte) error {
	m, err := decodeBSON[map[K]V](kind, data)
	if err != nil {
		return err
	}
	s.init()
	for k, v := range m {
		s.Set(k, v)
	}
	return nil
}

// ToMap to map
func (s *AMap[K, V]) ToMap() map[K]V {
	if s == nil || len(s.data) == 0 {
		return nil
	}
	ret := make(map[K]V, len(s.data))
	maps.Copy(ret, s.data)
	return ret
}
