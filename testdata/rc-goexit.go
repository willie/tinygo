package main

// Goroutines that end by runtime.Goexit deep in calls that hold references,
// with -gc=rc. It uses no defer, so it also runs without panic unwinding.

import "runtime"

type node struct {
	next  *node
	value int
}

// exitDeep calls Goexit depth calls down. Each call holds a new node in a
// local and in a stack array whose address is taken.
//
//go:noinline
func exitDeep(n *node, depth int) int {
	m := &node{next: n, value: depth}
	var pair [2]*node
	pair[0] = m
	keepPair(&pair)
	if depth == 0 {
		runtime.Goexit()
	}
	return exitDeep(m, depth-1) + pair[1].value
}

//go:noinline
func keepPair(pair *[2]*node) {
	pair[1] = pair[0]
}

//go:noinline
func start() {
	go exitDeep(&node{}, 4)
}

func live() int64 {
	for runtime.NumGoroutine() > 1 {
		runtime.Gosched()
	}
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapObjects)
}

func main() {
	// The first run fills the pool of goroutine stacks.
	start()
	before := live()
	for range 3 {
		start()
		live()
	}
	println("goexit left behind", live()-before)
}
