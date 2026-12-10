package main

// Tests reference counting (-gc=rc). Each case prints its result and the
// number of heap objects it left behind.

import (
	"reflect"
	"runtime"
	"sync/atomic"
	"unsafe"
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
	} {
		before := live()
		result := c.run()
		println(c.name, result, "left behind", live()-before)
	}
}
