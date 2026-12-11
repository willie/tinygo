package main

// Tests reference counting (-gc=rc). Each case prints its result and the
// number of heap objects it left behind.

import (
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"unsafe"
	"weak"
)

type node struct {
	left, right *node
	value       int
}

func build(depth int) *node {
	if depth == 0 {
		return &node{value: 1}
	}
	return &node{left: build(depth - 1), right: build(depth - 1), value: 1}
}

func (n *node) sum() int {
	if n == nil {
		return 0
	}
	return n.value + n.left.sum() + n.right.sum()
}

func tree() int {
	return build(10).sum()
}

// list reverses a linked list in place, which moves every pointer through
// loop variables that swap on each iteration.
func list() int {
	var head *node
	for i := 0; i < 1000; i++ {
		head = &node{left: head, value: i}
	}
	for round := 0; round < 3; round++ {
		var prev *node
		for n := head; n != nil; {
			next := n.left
			n.left = prev
			prev, n = n, next
		}
		head = prev
	}
	return head.value
}

func slices() int {
	var all []*node
	for i := 0; i < 100; i++ {
		all = append(all, &node{value: i})
	}
	half := make([]*node, 50)
	copy(half, all[50:])
	copy(all, all[1:])
	var onStack [4]*node
	copy(onStack[:], half)
	half[0] = nil
	return all[0].value + half[49].value + onStack[0].value + len(all)
}

var globalMap = map[int]*node{}

func maps() int {
	local := map[string]*node{}
	for i := 0; i < 100; i++ {
		globalMap[i] = &node{value: i}
		local[string(rune('a'+i%26))] = globalMap[i]
	}
	total := len(local)
	for _, n := range globalMap {
		total += n.value
	}
	for i := 0; i < 100; i++ {
		delete(globalMap, i)
	}
	return total
}

type shape interface{ area() int }

type square struct{ side *node }

func (s square) area() int { return s.side.value * s.side.value }

func interfaces() int {
	shapes := []shape{square{&node{value: 3}}, &square{&node{value: 4}}}
	total := 0
	for _, s := range shapes {
		total += s.area()
	}
	var boxed any = [2]int16{1, 2}
	return total + int(boxed.([2]int16)[1])
}

func closures() int {
	counter := &node{}
	add := func(n int) { counter.value += n }
	for i := 0; i < 10; i++ {
		add(i)
	}
	defer add(100)
	return counter.value
}

func pair() (*node, *node) {
	return &node{value: 1}, &node{value: 2}
}

func results() int {
	a, b := pair()
	return a.value + b.value
}

var swapped unsafe.Pointer

func swap() int {
	atomic.StorePointer(&swapped, unsafe.Pointer(&node{value: 7}))
	old := (*node)(atomic.SwapPointer(&swapped, nil))
	return old.value
}

var (
	boxedInteger   any
	capturedByFunc func() uintptr
	finalized      int
)

// storeAddress stores the address of an object as an integer in an interface
// and in a closure. Neither is a reference, so the object is freed on return.
//
//go:noinline
func storeAddress() {
	n := &node{value: 1}
	runtime.SetFinalizer(n, func(*node) { finalized++ })
	address := uintptr(unsafe.Pointer(n))
	boxedInteger = address
	capturedByFunc = func() uintptr { return address }
}

func integers() int {
	storeAddress()
	result := finalized
	if boxedInteger.(uintptr) != capturedByFunc() {
		result = -1
	}
	boxedInteger, capturedByFunc = nil, nil
	return result
}

type tagged struct {
	n   *node
	tag int
}

// fillStack stores into stack arrays with a run-time index. Their pointers
// are still released on return.
//
//go:noinline
func fillStack(n int) int {
	var plain [4]*node
	var nested [2][2]tagged
	for i := 0; i < n; i++ {
		plain[i] = &node{value: i}
		nested[i/2][i%2] = tagged{&node{value: i}, i}
		nested[i/2][i%2].tag++
	}
	return plain[n-1].value + nested[1][1].n.value + nested[1][1].tag
}

func stackArrays() int {
	return fillStack(4)
}

var taggedGlobal, taggedSource [4]tagged

func fillGlobal() {
	for i := range taggedGlobal {
		taggedGlobal[i] = tagged{&node{value: i}, i}
	}
}

var bigGlobal [100]*node

// globalSlices overwrites pointers in global arrays, which are outside the
// heap, with the clear, copy and append builtins and a whole array store.
func globalSlices() int {
	fillGlobal()
	clear(taggedGlobal[:])
	fillGlobal()
	copy(taggedGlobal[:], taggedSource[:])
	fillGlobal()
	appended := append(taggedGlobal[:0], taggedSource[:]...)
	fillGlobal()
	copy(taggedSource[:], taggedGlobal[:])
	clear(taggedGlobal[:])
	total := taggedSource[3].n.value + len(appended)
	clear(taggedSource[:])
	bigGlobal[0] = &node{}
	bigGlobal = [100]*node{}
	return total
}

var revived [2]*node

func fillRevived() {
	revived[0] = &node{}
	last := &node{}
	runtime.SetFinalizer(last, func(*node) { revived[0] = &node{value: 5} })
	revived[1] = last
}

// finalizerDuringClear has a finalizer store into memory that is being
// cleared. The store must not be lost.
func finalizerDuringClear() int {
	fillRevived()
	clear(revived[:])
	value := 0
	if revived[0] != nil {
		value = revived[0].value
	}
	revived[0] = nil
	return value
}

var reflectGlobal, reflectEmpty [4]tagged

func fillReflectGlobal() {
	for i := range reflectGlobal {
		reflectGlobal[i] = tagged{&node{value: i}, i}
	}
}

// reflectGlobals overwrites pointers in a global array through reflect.
func reflectGlobals() int {
	array := reflect.ValueOf(&reflectGlobal).Elem()
	fillReflectGlobal()
	reflect.Copy(array.Slice(0, 4), reflect.ValueOf(reflectEmpty[:]))
	fillReflectGlobal()
	array.Index(1).Set(reflect.ValueOf(tagged{}))
	reflect.Swapper(reflectGlobal[:])(0, 3)
	total := reflectGlobal[0].n.value
	array.SetZero()
	fillReflectGlobal()
	array.Slice(0, 4).Clear()
	return total
}

type family struct {
	parent weak.Pointer[family]
	child  *family
	value  int
}

var familyFreed int

// weakCycle frees a parent and child that point to each other, the child
// through a weak pointer.
//
//go:noinline
func weakCycle() int {
	freed := func(*family) { familyFreed++ }
	parent := &family{value: 1}
	runtime.SetFinalizer(parent, freed)
	child := &family{parent: weak.Make(parent), value: 2}
	runtime.SetFinalizer(child, freed)
	parent.child = child
	return child.parent.Value().value
}

func weakCycles() int {
	familyFreed = 0
	value := weakCycle()
	return value*10 + familyFreed
}

var (
	weakSeen     weak.Pointer[node]
	weakRevived  *node
	weakFinalNil bool
)

// newWeak returns weak pointers to a new object, which is freed on return,
// and to a field in it.
//
//go:noinline
func newWeak() (outer weak.Pointer[node], inner weak.Pointer[int], result int) {
	n := &node{value: 4}
	if weak.Make(n) == weak.Make(n) && weak.Make(n).Value() == n {
		result |= 1
	}
	outer, inner = weak.Make(n), weak.Make(&n.value)
	if inner == weak.Make(&n.value) && inner.Value() == &n.value &&
		*(*unsafe.Pointer)(unsafe.Pointer(&outer)) != *(*unsafe.Pointer)(unsafe.Pointer(&inner)) {
		result |= 2 // an interior pointer has its own handle
	}
	weakSeen = outer
	runtime.SetFinalizer(n, func(n *node) {
		weakFinalNil = weakSeen.Value() == nil
		weakRevived = n
	})
	return outer, inner, result
}

// weakHandles checks that a weak pointer has one handle per pointer, reads
// nil once its object is freed, also in the finalizer, and that a finalizer
// that revives the object does not bring the old weak pointer back.
func weakHandles() int {
	outer, inner, result := newWeak()
	if outer.Value() == nil && inner.Value() == nil && weakFinalNil {
		result |= 4
	}
	again := weak.Make(weakRevived)
	if again != outer && again.Value() == weakRevived {
		result |= 8
	}
	weakRevived, weakSeen = nil, weak.Pointer[node]{}
	return result
}

var weakGlobal node

// weakToGlobal makes a weak pointer to a global. Its handle is never freed.
func weakToGlobal() int {
	w := weak.Make(&weakGlobal)
	if w != weak.Make(&weakGlobal) || w.Value() != &weakGlobal {
		return 0
	}
	return 1
}

var bigKeep [][]byte

// bigObjectsLive uses pointers into a large slice at many offsets, a large
// map and many weak pointers, while the heap grows.
//
//go:noinline
func bigObjectsLive() int {
	s := make([]*node, 20000)
	for i := range s {
		s[i] = &node{value: i}
	}
	m := map[int]*node{}
	var ws []weak.Pointer[node]
	var interior []weak.Pointer[*node]
	total := 0
	for i := 0; i < len(s); i += 3 {
		p := &s[i]
		total += (*p).value % 7
		m[i] = *p
		if i%30 == 0 {
			ws = append(ws, weak.Make(*p))
			interior = append(interior, weak.Make(p))
		}
		if i%2000 == 0 {
			bigKeep = append(bigKeep, make([]byte, 256<<10))
		}
	}
	for _, w := range ws {
		if w.Value() == nil {
			total = -1
		}
	}
	for i, w := range interior {
		if w.Value() != &s[i*30] {
			total = -1
		}
	}
	return total + len(m)
}

// smallObjects fills the space of the large objects with small ones.
//
//go:noinline
func smallObjects() int {
	var list *node
	for i := range 30000 {
		list = &node{left: list, value: i}
	}
	n := 0
	for p := list; p != nil; p = p.left {
		n++
	}
	return n
}

func bigObjects() int {
	total := bigObjectsLive()
	bigKeep = nil
	return total + smallObjects()
}

type selfRef struct {
	me    *selfRef
	other *node
	count *int
	value int
	buf   []byte
	next  atomic.Pointer[selfRef]
}

var selfFreed int

func newSelf() *selfRef {
	s := &selfRef{buf: make([]byte, 100)}
	runtime.SetFinalizer(s, func(*selfRef) { selfFreed++ })
	s.me = s
	return s
}

// selfPointers stores pointers to an object into the object itself, directly,
// through a field and atomically, and overwrites them.
//
//go:noinline
func selfPointers() (weak.Pointer[selfRef], int) {
	s := newSelf()
	s.count = &s.value
	s.me = &selfRef{}
	s.me = s
	s.other = &node{value: 1}
	s.next.Store(s)
	s.next.Swap(s)
	s.next.CompareAndSwap(s, s)
	s.next.CompareAndSwap(nil, &selfRef{})
	t := newSelf()
	t.next.Store(s)
	s.next.Store(t)
	t.next.Store(t)
	return weak.Make(s), *s.count + s.other.value
}

type cell struct {
	p     *cell
	value int
}

// selfArrays keeps pointers into a slice in the slice itself and moves them
// with copy, clear, append and reflect.
//
//go:noinline
func selfArrays() int {
	a := make([]cell, 4)
	for i := range a {
		a[i] = cell{&a[(i+1)%4], i}
	}
	copy(a[1:], a[:3])
	b := make([]cell, 4)
	copy(b, a)
	reflect.Copy(reflect.ValueOf(b), reflect.ValueOf(a))
	reflect.ValueOf(&b[0]).Elem().Set(reflect.ValueOf(a[1]))
	total := b[0].p.value + b[3].p.value
	clear(a)
	c := make([]cell, 1, 1)
	c[0].p = &c[0]
	c = append(c, cell{value: 5})
	total += c[0].p.value + c[1].value
	c[0].p = &c[1]
	return total
}

var (
	oldArrayFreed int
	grown         []cell
)

// selfAppend grows a slice whose element points into its old backing array.
//
//go:noinline
func selfAppend() {
	c := make([]cell, 1, 1)
	runtime.SetFinalizer(&c[0], func(*cell) { oldArrayFreed++ })
	c[0].p = &c[0]
	grown = append(c, cell{})
}

func selfReferences() int {
	selfFreed, oldArrayFreed = 0, 0
	w, value := selfPointers()
	result := value*100 + selfFreed*10
	if w.Value() == nil {
		result++
	}
	selfAppend()
	// The old array lives while the new one points into it.
	result = result*10 + oldArrayFreed
	grown[0].p = nil
	result = result*10 + oldArrayFreed
	grown = nil
	return result*1000 + selfArrays()
}

//go:noinline
func buildString(n int) int {
	var b strings.Builder
	for range n {
		b.WriteString("ab")
	}
	return b.Len()
}

func builders() int {
	return buildString(10) + buildString(100000)
}

// mapLookups reuses one result buffer for a hit and then a miss.
//
//go:noinline
func mapLookups() int {
	m := map[int]*node{0: {value: 5}}
	total := 0
	for i := 0; i < 4; i++ {
		if v := m[i%2]; v != nil {
			total += v.value
		}
	}
	// The same, where the miss is in a nil map.
	ints := []map[int]*node{{0: {value: 7}}, nil}
	strs := []map[string]*node{{"a": {value: 9}}, nil}
	for i := 0; i < 4; i++ {
		if v := ints[i%2][0]; v != nil {
			total += v.value
		}
		if v := strs[i%2]["a"]; v != nil {
			total += v.value
		}
	}
	// A value too large to copy pointer by pointer.
	big := []map[int][2000]*node{{0: {1999: {value: 11}}}, nil}
	for i := 0; i < 4; i++ {
		if v := big[i%2][0]; v[1999] != nil {
			total += v[1999].value
		}
	}
	return total
}

var dropFreed int

func newDropped() *node {
	n := &node{left: &node{value: 5}}
	runtime.SetFinalizer(n.left, func(*node) { dropFreed++ })
	return n
}

// keepLoaded uses a loaded pointer after a store drops its object, so the
// object lives until the function returns.
//
//go:noinline
func keepLoaded() int {
	n := newDropped()
	left := n.left
	n.left = nil
	return left.value*10 + dropFreed
}

// dropLoaded uses a loaded pointer only before the store, so the store frees
// its object.
//
//go:noinline
func dropLoaded() int {
	n := newDropped()
	value := n.left.value
	n.left = nil
	return value*10 + dropFreed
}

func drops() int {
	dropFreed = 0
	kept := keepLoaded()
	dropFreed = 0
	return kept*100 + dropLoaded()
}

func live() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapObjects
}

func main() {
	// The first finalizer allocates the runtime's table of them.
	runtime.SetFinalizer(new(node), func(*node) {})
	for _, c := range []struct {
		name string
		run  func() int
	}{
		{"tree", tree},
		{"list", list},
		{"slices", slices},
		{"maps", maps},
		{"interfaces", interfaces},
		{"closures", closures},
		{"results", results},
		{"swap", swap},
		{"integers", integers},
		{"arrays", stackArrays},
		{"globals", globalSlices},
		{"finalizer", finalizerDuringClear},
		{"reflect", reflectGlobals},
		{"weak", weakCycles},
		{"handles", weakHandles},
		{"big", bigObjects},
		{"self", selfReferences},
		{"builder", builders},
		{"lookups", mapLookups},
		{"global", weakToGlobal},
		{"drops", drops},
	} {
		before := live()
		result := c.run()
		println(c.name, result, "left behind", live()-before)
	}
}
