package gsmodel

// 字段掩码和列表下标直接存入 slot，映射通过 mapEntry 保存具体类型的键。
type dirtyParent interface {
	link() *parentLink
	markChild(uint64)
}

type parentLink struct {
	parent dirtyParent
	slot   uint64
}

func (p *parentLink) link() *parentLink { return p }

func (p *parentLink) attach(next parentLink) {
	if p.parent != nil {
		panic("model 已有父节点，请先移除")
	}
	// 比较内嵌链接的地址，兼容通过 DirtyModel 嵌入的不同模型类型。
	for ancestor := next.parent; ancestor != nil; {
		link := ancestor.link()
		if link == p {
			panic("model 不能形成循环引用")
		}
		ancestor = link.parent
	}
	*p = next
}

func (p *parentLink) detach() { *p = parentLink{} }

func (p *parentLink) propagate() {
	if p.parent != nil {
		p.parent.markChild(p.slot)
	}
}

type DirtyModel struct {
	parentLink
	dirty, replaced uint64
}

func (s *DirtyModel) IsDirty() bool { return s != nil && s.dirty != 0 }

// CleanDirty 只清理当前 DirtyModel 自身的脏位；请调用生成模型自身的 CleanDirty 以清理子树。
func (s *DirtyModel) CleanDirty() {
	if s != nil {
		s.dirty, s.replaced = 0, 0
	}
}
func (s *DirtyModel) markChild(mask uint64) { s.UpdateDirty(mask) }

func (s *DirtyModel) UpdateDirty(mask uint64) {
	if s.dirty&mask == mask {
		return
	}
	s.dirty |= mask
	s.propagate()
}
func (s *DirtyModel) GetDirty() uint64            { return s.dirty }
func (s *DirtyModel) IsReplaced(mask uint64) bool { return s.replaced&mask != 0 }

// ReplaceChild 先绑定新节点，避免绑定失败时破坏旧关系。
func (s *DirtyModel) ReplaceChild[V any, T interface {
	*V
	iDirtyModel
}](slot *T, value T, mask uint64) {
	// nil → nil 也表示显式清除，部分加载的模型仍需写入 null 或 $unset。
	if *slot == value && value != nil {
		return
	}
	if value != nil {
		value.attach(parentLink{parent: s, slot: mask})
	}
	if *slot != nil {
		(*slot).detach()
	}
	*slot = value
	s.replaced |= mask
	s.UpdateDirty(mask)
}
