package gsmodel

import (
	"encoding"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/bsoncodec"
	"go.mongodb.org/mongo-driver/bson/bsontype"
)

// DMap ----------------------------------DMap-------------------------------------
// DMap map的包装
// @K key的类型
// @V value的类型
type DMap[K MapKey, V any] struct {
	data map[K]V `bson:"map"`
	//
	dirty    map[K]bool //被新增/修改的key,生成$set
	removed  map[K]bool //被删除的key,生成$unset
	dirtyAll bool
	parentLink
	//
	keyKind   reflect.Kind
	keyCustom bool
}

var (
	keyMarshalerType  = reflect.TypeFor[bsoncodec.KeyMarshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

func NewDMap[K MapKey, V any]() *DMap[K, V] {
	ret := &DMap[K, V]{}
	ret.init()
	return ret
}
func (s *DMap[K, V]) init() {
	for _, v := range s.data {
		detachChild(v)
	}
	s.data = make(map[K]V)
	s.dirty = make(map[K]bool)
	s.removed = make(map[K]bool)
	s.initKeyTraits()
}

func (s *DMap[K, V]) initKeyTraits() {
	t := reflect.TypeFor[K]()
	s.keyKind = t.Kind()
	if s.keyKind != reflect.String {
		s.keyCustom = t.Implements(keyMarshalerType) || t.Implements(textMarshalerType)
	} else {
		s.keyCustom = false
	}
}

func (s *DMap[K, V]) ensureKeyTraits() {
	if s.keyKind == reflect.Invalid {
		s.initKeyTraits()
	}
}

// Len 长度
func (s *DMap[K, V]) Len() int {
	if s == nil {
		return 0
	}
	return len(s.data)
}

// Clean 重置清空list
func (s *DMap[K, V]) Clean() {
	if s == nil || len(s.data) == 0 {
		return
	}
	for _, v := range s.data {
		detachChild(v)
	}
	s.data = make(map[K]V)
	s.updateDirtyAll()
}

// Get 设置值
func (s *DMap[K, V]) Get(k K) V {
	if s == nil {
		panic("map is nil")
	}
	return s.data[k]
}

type mapEntry[K MapKey, V any] struct {
	owner *DMap[K, V]
	key   K
}

func (e mapEntry[K, V]) link() *parentLink  { return &e.owner.parentLink }
func (e mapEntry[K, V]) markChild(_ uint64) { e.owner.updateDirty(e.key) }

// entryFor 从被替换子对象的父链接复用同一 key 的 mapEntry，避免维护第二张映射。
func (s *DMap[K, V]) entryFor(k K, old iDirtyModel) *mapEntry[K, V] {
	if old != nil {
		if e, ok := old.link().parent.(*mapEntry[K, V]); ok && e.owner == s && e.key == k {
			return e
		}
	}
	return &mapEntry[K, V]{owner: s, key: k}
}

// Set 设置新值
func (s *DMap[K, V]) Set(k K, v V) {
	if s == nil {
		panic("map is nil")
	}
	//
	if s.data == nil {
		s.init()
	}
	// 普通值无需分配 mapEntry。
	old := child(s.data[k])
	if d := child(v); d != nil {
		if !swapChild(old, d, parentLink{parent: s.entryFor(k, old), slot: 0}) {
			return
		}
	} else if old != nil {
		old.detach()
	}
	s.data[k] = v
	delete(s.removed, k) //重新赋值,取消删除标记
	s.updateDirty(k)
}

// Remove 删除
func (s *DMap[K, V]) Remove(k K) {
	if s == nil {
		panic("map is nil")
	}
	if _, ok := s.data[k]; !ok {
		return
	}
	detachChild(s.data[k])
	delete(s.data, k)
	delete(s.dirty, k) //取消$set标记
	s.updateRemoved(k) //标记为$unset
}

// Range 遍历
func (s *DMap[K, V]) Range(f func(K, V) bool) {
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

// IsDirty 是否为脏
func (s *DMap[K, V]) IsDirty() bool {
	if s == nil {
		return false
	}
	return s.dirtyAll || len(s.dirty) > 0 || len(s.removed) > 0
}

// CleanDirty 清楚脏标记
func (s *DMap[K, V]) CleanDirty() {
	if s == nil {
		return
	}
	if s.dirtyAll {
		for _, v := range s.data {
			if d := child(v); d != nil && d.IsDirty() {
				d.CleanDirty()
			}
		}
	} else {
		for k := range s.dirty {
			if d := child(s.data[k]); d != nil && d.IsDirty() {
				d.CleanDirty()
			}
		}
	}
	//即使data已被清空,也必须复位脏标记,否则BuildBson会重复吐出更新
	s.dirtyAll = false
	clear(s.dirty)
	clear(s.removed)
}

// 点路径不能表达特殊字符串键。驱动优先使用字符串底层值，再考虑自定义编码。
func (s *DMap[K, V]) requiresFullMap(key K) bool {
	s.ensureKeyTraits()
	if s.keyKind == reflect.String {
		k := reflect.ValueOf(key).String()
		return k == "" || strings.HasPrefix(k, "$") || strings.Contains(k, ".")
	}
	return s.keyCustom
}

// updateDirty 标记键值变更
func (s *DMap[K, V]) updateDirty(k K) {
	//如果已经allDirty了就不用管了
	if s.dirtyAll || s.dirty[k] {
		return
	}
	if s.requiresFullMap(k) {
		s.updateDirtyAll()
		return
	}
	s.dirty[k] = true
	s.propagate()
}

// updateRemoved 标记key被删除(生成$unset)
func (s *DMap[K, V]) updateRemoved(k K) {
	if s.dirtyAll || s.removed[k] {
		return
	}
	if s.requiresFullMap(k) {
		s.updateDirtyAll()
		return
	}
	s.removed[k] = true
	s.propagate()
}

// updateDirtyAll 更新整个对象为脏
func (s *DMap[K, V]) updateDirtyAll() {
	if s.dirtyAll {
		return
	}
	s.dirtyAll = true
	s.propagate()
}

// String toString
func (s *DMap[K, V]) String() string {
	if s == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%v", s.data)
}

// MarshalJSON json序列化
func (s DMap[K, V]) MarshalJSON() ([]byte, error) {
	return json.Marshal(mapData(s.data))
}

// UnmarshalJSON json反序列化
func (s *DMap[K, V]) UnmarshalJSON(data []byte) error {
	var m map[K]V
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	s.init()
	s.updateDirtyAll()
	for k, v := range m {
		s.Set(k, v)
	}
	return nil
}

// ProxyBSON 将映射交给驱动，兼容顶层文档及嵌套的 null。
func (s DMap[K, V]) ProxyBSON() (any, error) {
	return mapData(s.data), nil
}

func (s *DMap[K, V]) UnmarshalBSON(data []byte) error {
	return s.UnmarshalBSONValue(bsontype.EmbeddedDocument, data)
}

func (s *DMap[K, V]) UnmarshalBSONValue(kind bsontype.Type, data []byte) error {
	m, err := decodeBSON[map[K]V](kind, data)
	if err != nil {
		return err
	}
	s.init()
	s.updateDirtyAll()
	for k, v := range m {
		s.Set(k, v)
	}
	return nil
}

// 默认 BSON 键取底层值，忽略自定义 String 方法。
func (s *DMap[K, V]) pathKey(k K) string {
	s.ensureKeyTraits()
	v := reflect.ValueOf(k)
	switch s.keyKind {
	case reflect.String:
		return v.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	default:
		return strconv.FormatUint(v.Uint(), 10)
	}
}

// BuildBson bson的增量更新
func (s *DMap[K, V]) BuildBson(m bson.M, preKey string) {
	if len(s.dirty) == 0 && len(s.removed) == 0 && !s.dirtyAll {
		return
	}
	if s.dirtyAll {
		AddSetDirtyM(m, preKey, s)
		return
	}
	for k := range s.dirty {
		AddSetDirtyM(m, MakeBsonKey(s.pathKey(k), preKey), s.data[k])
	}
	for k := range s.removed {
		AddUnsetDirtyM(m, MakeBsonKey(s.pathKey(k), preKey))
	}
}

// ToMap to map
func (s *DMap[K, V]) ToMap() map[K]V {
	if s == nil || len(s.data) == 0 {
		return nil
	}
	ret := make(map[K]V, len(s.data))
	maps.Copy(ret, s.data)
	return ret
}
