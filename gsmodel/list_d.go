package gsmodel

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/bsontype"
)

// DList ----------------------DList-----------------------
type DList[T any] struct {
	data []T `bson:"data"`
	//
	dirty    map[uint64]bool
	dirtyAll bool
	parentLink
}

func NewDList[T any]() *DList[T] {
	ret := &DList[T]{}
	ret.init()
	return ret
}
func (s *DList[T]) init() {
	for _, v := range s.data {
		detachChild(v)
	}
	s.data = make([]T, 0)
	s.dirty = make(map[uint64]bool)
}

// Len 长度
func (s *DList[T]) Len() int {
	if s == nil {
		return 0
	}
	return len(s.data)
}

// Clean 重置清空list
func (s *DList[T]) Clean() {
	if s == nil || len(s.data) == 0 {
		return
	}
	for _, v := range s.data {
		detachChild(v)
	}
	s.data = make([]T, 0)
	s.updateDirtyAll()
}

// Get 设置值
func (s *DList[T]) Get(idx int) T {
	if s == nil {
		panic("DList is nil")
	}
	l := s.Len()
	if idx < 0 || idx >= l {
		panic(fmt.Sprintf("DList get idx out of range, len:%d|idx:%d", l, idx))
	}
	return s.data[idx]
}

// Set 设置新值
func (s *DList[T]) Set(idx uint64, v T) {
	if s == nil {
		panic("DList is nil")
	}
	l := uint64(s.Len())
	if idx >= l {
		panic(fmt.Sprintf("DList set idx out of range, len:%d|idx:%d", l, idx))
	}
	//
	if !swapChild(child(s.data[idx]), child(v), parentLink{parent: s, slot: idx}) {
		return
	}
	s.data[idx] = v
	s.markChild(idx)
}

// Append 追加
func (s *DList[T]) Append(vs ...T) {
	if s == nil {
		panic("DList is nil")
	}
	if s.dirty == nil {
		s.init()
	}
	for _, v := range vs {
		idx := uint64(s.Len())
		//
		if d := child(v); d != nil {
			d.attach(parentLink{parent: s, slot: idx})
		}
		s.data = append(s.data, v)
		s.markChild(idx)
	}
}

// Remove 删除 注:因为删除不太好处理list对应的bson的更新,所以这里用了DirtyAll
func (s *DList[T]) Remove(idx int) {
	if s == nil {
		panic("DList is nil")
	}
	l := s.Len()
	if idx < 0 || idx >= l {
		panic(fmt.Sprintf("DList remove idx out of range, len:%d|idx:%d", l, idx))
	}
	detachChild(s.data[idx])
	s.data = slices.Delete(s.data, idx, idx+1)
	for i := idx; i < len(s.data); i++ {
		if d := child(s.data[i]); d != nil {
			d.link().slot = uint64(i)
		}
	}
	s.updateDirtyAll()
}

// Range 遍历
func (s *DList[T]) Range(f func(idx int, v T) bool) {
	if s == nil {
		panic("DList is nil")
	}
	if f == nil {
		return
	}
	for idx, v := range s.data {
		if _continue := f(idx, v); !_continue {
			break
		}
	}
}

// IsDirty 是否为脏
func (s *DList[T]) IsDirty() bool {
	if s == nil {
		return false
	}
	return s.dirtyAll || len(s.dirty) > 0
}

// CleanDirty 清楚脏标记
func (s *DList[T]) CleanDirty() {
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
}

// markChild 标记脏
func (s *DList[T]) markChild(n uint64) {
	//如果已经allDirty了就不用管了
	if s.dirtyAll || s.dirty[n] {
		return
	}
	s.dirty[n] = true
	s.propagate()
}

// updateDirtyAll 标记所有都为脏
func (s *DList[T]) updateDirtyAll() {
	if s.dirtyAll {
		return
	}
	s.dirtyAll = true
	s.propagate()
}

// String toString
func (s *DList[T]) String() string {
	if s == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%v", s.data)
}

// MarshalJSON json序列化
func (s DList[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(listData(s.data))
}

// UnmarshalJSON json反序列化
func (s *DList[T]) UnmarshalJSON(data []byte) error {
	var list []T
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	s.init()
	s.updateDirtyAll()
	for _, v := range list {
		s.Append(v)
	}
	return nil
}

// MarshalBSONValue bson序列化。值接收者让非指针列表值也走数组编码，nil 指针由驱动处理。
func (s DList[T]) MarshalBSONValue() (bsontype.Type, []byte, error) {
	return bson.MarshalValue(listData(s.data))
}

// UnmarshalBSONValue bson反序列化
func (s *DList[T]) UnmarshalBSONValue(kind bsontype.Type, data []byte) error {
	list, err := decodeBSON[[]T](kind, data)
	if err != nil {
		return err
	}
	s.init()
	s.updateDirtyAll()
	for _, v := range list {
		s.Append(v)
	}
	return nil
}

// BuildBson bson的增量更新
func (s *DList[T]) BuildBson(m bson.M, preKey string) {
	if len(s.dirty) == 0 && !s.dirtyAll {
		return
	}
	if s.dirtyAll {
		AddSetDirtyM(m, preKey, s)
	} else {
		for idx := range s.dirty {
			AddSetDirtyM(m, MakeBsonKey(strconv.FormatUint(idx, 10), preKey), s.data[idx])
		}
	}
}

// ToList to lint
func (s *DList[T]) ToList() []T {
	if s == nil || len(s.data) == 0 {
		return nil
	}
	ret := make([]T, len(s.data))
	copy(ret, s.data)
	return ret
}
