package main

// Tests the cycle collector of reference counting (-gc=rc). Each case prints
// its result and the number of heap objects it left behind after runtime.GC.

import (
	"runtime"
	"time"
	"weak"
)

type node struct {
	next, prev *node
	value      int
}

var cleaned int

func clean(int) { cleaned++ }

//go:noinline
func dropPair() {
	a := &node{value: 1}
	b := &node{value: 2, next: a}
	a.next = b
	runtime.AddCleanup(a, clean, 0)
}

// pairs drops two objects that point to each other.
func pairs() int {
	cleaned = 0
	for range 10 {
		dropPair()
	}
	runtime.GC()
	return cleaned
}

// parser keeps a function that refers to the parser, as go/parser does.
type parser struct {
	errors []string
	report func(string)
	tokens []*node
}

//go:noinline
func dropParser() {
	p := &parser{}
	p.report = func(msg string) { p.errors = append(p.errors, msg) }
	for i := range 20 {
		p.tokens = append(p.tokens, &node{value: i})
	}
	p.report("x")
	runtime.AddCleanup(p, clean, 0)
}

func closures() int {
	cleaned = 0
	for range 10 {
		dropParser()
	}
	runtime.GC()
	return cleaned
}

// treeNode links to its parent and siblings, as goldmark's nodes do.
type treeNode struct {
	parent, first, last, prev, next *treeNode
	value                           int
}

func (n *treeNode) add(c *treeNode) {
	c.parent = n
	if n.last == nil {
		n.first = c
	} else {
		n.last.next = c
		c.prev = n.last
	}
	n.last = c
}

func buildTree(depth, width int) *treeNode {
	n := &treeNode{value: 1}
	if depth > 0 {
		for range width {
			n.add(buildTree(depth-1, width))
		}
	}
	return n
}

//go:noinline
func dropTree() {
	runtime.AddCleanup(buildTree(6, 3), clean, 0)
}

func trees() int {
	cleaned = 0
	dropTree()
	runtime.GC()
	return cleaned
}

func (n *treeNode) sum() int {
	total := n.value
	for c := n.first; c != nil; c = c.next {
		total += c.sum()
	}
	return total
}

var keptTree *treeNode

// kept keeps a tree in a global and a long list on the stack across a
// collection. The list is longer than the stack of the marking.
func kept() int {
	keptTree = buildTree(5, 3)
	var list *node
	for i := range 10000 {
		list = &node{next: list, value: i}
		if list.next != nil {
			list.next.prev = list
		}
	}
	runtime.GC()
	total := keptTree.sum()
	for n := list; n != nil; n = n.next {
		total += n.value
	}
	keptTree = nil
	return total
}

type final struct {
	self *final
}

var finalized int

//go:noinline
func dropFinalized() {
	f := &final{}
	f.self = f
	g := &final{self: f}
	f.self = g
	runtime.SetFinalizer(f, func(*final) { finalized++ })
}

// finalizers keeps a cycle with a finalizer, as Go does.
func finalizers() int {
	finalized = 0
	dropFinalized()
	runtime.GC()
	return finalized
}

//go:noinline
func weakToPair() weak.Pointer[node] {
	a := &node{value: 1}
	a.next = &node{next: a}
	return weak.Make(a)
}

//go:noinline
func weakLive(w weak.Pointer[node]) bool {
	return w.Value() != nil
}

// weaks drops a pair that a weak pointer refers to.
func weaks() int {
	w := weakToPair()
	before := weakLive(w)
	runtime.GC()
	if before && w.Value() == nil {
		return 1
	}
	return 0
}

//go:noinline
func dropManyPairs(n int) {
	for i := range n {
		a := &node{value: i}
		a.next = &node{next: a}
	}
}

// pressure drops pairs without calling runtime.GC. Allocation collects them.
func pressure() int {
	before := heapObjects()
	dropManyPairs(200000)
	if heapObjects() < before+100000 {
		return 1
	}
	return 0
}

// An owner and its partner point to each other.
type owner struct {
	partner *owner
	owned   *node
}

var ownedFinalized int

//go:noinline
func dropOwner() {
	o := &owner{owned: &node{value: 1}}
	o.partner = &owner{partner: o}
	runtime.SetFinalizer(o.owned, func(*node) { ownedFinalized++ })
}

// owners drops cycles that hold the only reference to an object with a
// finalizer. The object is freed with them and its finalizer runs.
func owners() int {
	ownedFinalized = 0
	for range 5 {
		dropOwner()
	}
	runtime.GC()
	return ownedFinalized
}

var ownedCleaned int

func cleanOwned(int) { ownedCleaned++ }

//go:noinline
func dropCleanOwner() {
	o := &owner{owned: &node{value: 1}}
	o.partner = &owner{partner: o}
	runtime.AddCleanup(o.owned, cleanOwned, 0)
}

// allocCleanups drops cycles that hold the only reference to an object with
// a cleanup, then allocates until the heap fills. A collection that an
// allocation runs keeps them, so no cleanup runs inside the allocation, but
// frees the other cycles. runtime.GC frees them.
func allocCleanups() int {
	ownedCleaned = 0
	for range 5 {
		dropCleanOwner()
	}
	before := heapObjects()
	dropManyPairs(2000000)
	bounded := 0
	if heapObjects() < before+1000000 {
		bounded = 1
	}
	during := ownedCleaned
	runtime.GC()
	return bounded*100 + during*10 + ownedCleaned
}

var revived int

func reviveOther(w weak.Pointer[node]) {
	if w.Value() != nil {
		revived++
	}
}

// dropWeakOwners drops two cycles that each hold the only reference to a node.
// The first node's cleanup asks for the second through a weak pointer.
//
//go:noinline
func dropWeakOwners() {
	first := &owner{owned: &node{value: 1}}
	first.partner = &owner{partner: first}
	second := &owner{owned: &node{value: 2}}
	second.partner = &owner{partner: second}
	runtime.AddCleanup(first.owned, reviveOther, weak.Make(second.owned))
	runtime.AddCleanup(second.owned, cleanOwned, 0)
}

// heldWeak lets allocations keep both nodes, then frees them together. No
// cleanup sees a node that the same collection frees.
func heldWeak() int {
	revived, ownedCleaned = 0, 0
	for range 5 {
		dropWeakOwners()
	}
	dropManyPairs(2000000)
	runtime.GC()
	return revived*10 + ownedCleaned
}

// chainNode links a chain in an order unrelated to where its nodes are.
type chainNode struct {
	next, back *chainNode
	owned      *node
}

//go:noinline
func dropChain(n int) {
	nodes := make([]*chainNode, n)
	for i := range nodes {
		nodes[i] = &chainNode{}
	}
	// A cycle of two leads into the chain, whose last node holds the only
	// reference to an object with a cleanup.
	x := 1
	for i := 0; i < n-1; i++ {
		x = (x*1103515245 + 12345) & 0x7fffffff
		j := i + 1 + x%(n-i-1)
		nodes[i+1], nodes[j] = nodes[j], nodes[i+1]
		nodes[i].next = nodes[i+1]
	}
	nodes[n-1].owned = &node{value: 1}
	runtime.AddCleanup(nodes[n-1].owned, cleanOwned, 0)
	nodes[0].back = &chainNode{next: nodes[0]}
	nodes[0].back.back = nodes[0]
}

// chains drops a long chain that leads to an object with a cleanup, then
// allocates until the heap fills. The other cycles are still freed.
func chains() int {
	ownedCleaned = 0
	dropChain(5000)
	before := heapObjects()
	dropManyPairs(2000000)
	bounded := 0
	if heapObjects() < before+1000000 {
		bounded = 1
	}
	during := ownedCleaned
	runtime.GC()
	return bounded*100 + during*10 + ownedCleaned
}

//go:noinline
func weakPairs() (weak.Pointer[node], weak.Pointer[node]) {
	a := &node{value: 1}
	a.next = &node{next: a}
	return weak.Make(a), weak.Make(a.next)
}

// weakOnly drops a pair whose members hold the only weak pointers, so
// clearing them empties the map of weak pointers.
func weakOnly() int {
	w1, w2 := weakPairs()
	runtime.GC()
	if w1.Value() == nil && w2.Value() == nil {
		return 1
	}
	return 0
}

//go:noinline
func dropStopped(n int) {
	for i := range n {
		a := &node{value: i}
		a.next = &node{next: a}
		runtime.AddCleanup(a, clean, 0).Stop()
	}
}

// stopped drops pairs whose cleanup was stopped. Allocation collects them.
func stopped() int {
	before := heapObjects()
	dropStopped(20000)
	dropManyPairs(200000)
	if heapObjects() < before+10000 {
		return 1
	}
	return 0
}

// A holder and its partner point to each other.
type timerHolder struct {
	self  *timerHolder
	timer *time.Timer
}

//go:noinline
func dropTimer() {
	h := &timerHolder{timer: time.NewTimer(time.Hour)}
	h.self = &timerHolder{self: h}
	h.timer.Stop()
}

// timers drops a stopped timer that a cycle refers to, then makes more.
func timers() int {
	for range 40 {
		dropTimer()
	}
	runtime.GC()
	for range 40 {
		time.NewTimer(time.Hour).Stop()
	}
	runtime.GC()
	return 1
}

func heapObjects() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapObjects
}

func main() {
	// The first finalizer and cleanup allocate the runtime's tables of them.
	runtime.SetFinalizer(new(node), func(*node) {})
	runtime.AddCleanup(new(node), clean, 0)
	runtime.GC()
	for _, c := range []struct {
		name string
		run  func() int
	}{
		{"pairs", pairs},
		{"closures", closures},
		{"trees", trees},
		{"kept", kept},
		{"finalizers", finalizers},
		{"weak", weaks},
		{"pressure", pressure},
		{"stopped", stopped},
		{"owners", owners},
		{"alloc cleanups", allocCleanups},
		{"chains", chains},
		{"held weak", heldWeak},
		{"timers", timers},
		{"weak only", weakOnly},
	} {
		before := heapObjects()
		result := c.run()
		runtime.GC()
		println(c.name, result, "left behind", heapObjects()-before)
	}
}
