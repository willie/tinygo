package main

// Panics that unwind past calls holding references, with -gc=rc.

import (
	"os"
	"runtime"
)

type node struct {
	left  *node
	value int
}

// unwindDeep panics depth calls down. Each call holds a new node in a local
// and in a stack array whose address is taken, and the panic value is a node.
//
//go:noinline
func unwindDeep(n *node, depth int) int {
	m := &node{left: n, value: depth}
	var pair [2]*node
	pair[0] = m
	keepPair(&pair)
	if depth == 0 {
		panic(m)
	}
	return unwindDeep(m, depth-1) + pair[1].value
}

//go:noinline
func keepPair(pair *[2]*node) {
	pair[1] = pair[0]
}

var deferred int

// deferring runs a deferred call while the panic passes through it.
//
//go:noinline
func deferring() int {
	defer func() { deferred++ }()
	return unwindDeep(&node{}, 4)
}

// recoverDeep returns 1 once it has recovered a node from unwindDeep.
//
//go:noinline
func recoverDeep() (result int) {
	defer func() {
		if n, ok := recover().(*node); ok && n.value == 0 {
			result = 1
		}
	}()
	return deferring()
}

// dropRecovering drops a node whose finalizer panics and recovers.
//
//go:noinline
func dropRecovering() {
	runtime.SetFinalizer(&node{}, func(*node) {
		defer func() { recover() }()
		panic("inside")
	})
}

// unwinding recovers panics that skip calls holding references, and one that
// stays inside a finalizer.
func unwinding() int {
	deferred = 0
	total := 0
	for range 3 {
		total += recoverDeep()
	}
	dropRecovering()
	for range 3 {
		total += inlinedCatch()
	}
	return total + deferred
}

// holdAcross is inlined into its caller. It holds a new node across a call
// that panics unless ok.
//
//go:inline
func holdAcross(n *node, ok bool) int {
	m := &node{left: n}
	return panicUnless(m, ok) + m.value
}

//go:noinline
func panicUnless(n *node, ok bool) int {
	if !ok {
		panic(n)
	}
	return 1
}

// inlinedCatch holds nothing itself and recovers the panic from the inlined
// holdAcross.
//
//go:noinline
func inlinedCatch() (r int) {
	defer func() {
		if recover() != nil {
			r = 1
		}
	}()
	// The compiler cannot tell that this panics.
	return holdAcross(nil, len(os.Args) == 0)
}

var stolen, caught int

// dropInPanic holds the last reference to a node whose finalizer calls
// recover. The panic releases it on the way out.
//
//go:noinline
func dropInPanic() {
	n := &node{}
	runtime.SetFinalizer(n, func(*node) {
		if recover() != nil {
			stolen++
		}
	})
	sinkNode = n
	sinkNode = nil
	panic("dropInPanic")
}

var sinkNode *node

// finalizerRecover checks that only the deferred call recovers the panic.
//
//go:noinline
func finalizerRecover() {
	defer func() {
		if recover() != nil {
			caught++
		}
	}()
	dropInPanic()
}

func live() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapObjects)
}

func main() {
	// The first run allocates what the runtime keeps, like the finalizer table.
	unwinding()
	before := live()
	result := unwinding()
	println("unwinding", result, "left behind", live()-before)
	finalizerRecover()
	println("stolen", stolen, "caught", caught)
}
