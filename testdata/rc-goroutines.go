package main

// Tests reference counting (-gc=rc) with goroutines. Each case prints its
// result and the number of heap objects it left behind.

import (
	"iter"
	"runtime"
	"sync"
	"time"
	"unsafe"
	"weak"
)

type node struct {
	next  *node
	value int
}

// arguments passes pointers to goroutines that run after the caller returns.
func arguments() int {
	var wg sync.WaitGroup
	results := make([]int, 10)
	start(&wg, results)
	wg.Wait()
	total := 0
	for _, r := range results {
		total += r
	}
	return total
}

//go:noinline
func start(wg *sync.WaitGroup, results []int) {
	for i := range results {
		wg.Add(1)
		go func(n *node, out *int) {
			runtime.Gosched()
			*out = n.value + n.next.value
			wg.Done()
		}(&node{next: &node{value: i}, value: 1}, &results[i])
	}
}

// channels sends pointers through unbuffered and buffered channels, so the
// sender blocks while it holds the value.
func channels() int {
	unbuffered := make(chan *node)
	buffered := make(chan *node, 4)
	go send(unbuffered, 5)
	go send(buffered, 5)
	total := 0
	for range 5 {
		total += (<-unbuffered).value + (<-buffered).value
	}
	return total
}

//go:noinline
func send(ch chan *node, n int) {
	for i := range n {
		ch <- &node{value: i}
	}
}

// selects sends and receives pointers in select statements.
func selects() int {
	a := make(chan *node)
	b := make(chan *node)
	done := make(chan bool)
	go func() {
		for range 4 {
			select {
			case a <- &node{value: 1}:
			case b <- &node{value: 2}:
			}
		}
		done <- true
	}()
	total := 0
	for range 4 {
		select {
		case n := <-a:
			total += n.value
		case n := <-b:
			total += n.value
		}
	}
	<-done
	return total
}

// polls receives in a non-blocking select and with comma-ok until the
// channel is closed.
func polls() int {
	ch := make(chan *node, 2)
	go send(ch, 6)
	total := 0
	for total < 15 {
		select {
		case n := <-ch:
			total += n.value
		default:
			runtime.Gosched()
		}
	}
	close(ch)
	n, ok := <-ch
	if n != nil || ok {
		return -1
	}
	return total
}

// integers passes words that look like pointers between goroutine stacks.
// They are integers, so they are not counted.
func integers() int {
	ch := make(chan uintptr)
	go func() {
		for range 5 {
			ch <- uintptr(unsafe.Pointer(&node{value: 1}))
		}
	}()
	total := 0
	for range 5 {
		if <-ch != 0 {
			total++
		}
	}
	return total
}

// pulls runs iterators as coroutines, to the end and stopped early.
func pulls() int {
	n := &node{value: 2}
	seq := func(yield func(*node) bool) {
		for i := range 3 {
			if !yield(&node{value: i * n.value}) {
				return
			}
		}
	}
	total := 0
	for _, early := range []bool{false, true} {
		next, stop := iter.Pull(iter.Seq[*node](seq))
		for {
			v, ok := next()
			if !ok {
				break
			}
			total += v.value
			if early {
				break
			}
		}
		stop()
	}
	return total
}

// large receives a value too big for a stack slot in a select.
func large() int {
	a := make(chan [1025]*node, 1)
	b := make(chan *node)
	var v [1025]*node
	v[1024] = &node{value: 9}
	a <- v
	select {
	case got := <-a:
		return got[1024].value
	case <-b:
		return -1
	}
}

// timers drops timers and their channels in each way a program can, and
// keeps one side alive across runtime.GC to check the other is not freed.
func timers() int {
	total := 0
	// A timeout that loses the select.
	ready := make(chan int, 1)
	ready <- 1
	select {
	case n := <-ready:
		total += n
	case <-time.After(time.Hour):
	}
	// A timer that fires, and one that is stopped.
	<-time.After(time.Millisecond)
	total++
	if time.NewTimer(time.Hour).Stop() {
		total++
	}
	// A ticker.
	tick := time.NewTicker(time.Millisecond)
	<-tick.C
	tick.Stop()
	total++
	// Only the channel is kept.
	after := time.After(time.Millisecond)
	runtime.GC()
	<-after
	total++
	// Only the timer is kept.
	timer := time.NewTimer(time.Millisecond)
	runtime.GC()
	<-timer.C
	timer.Reset(time.Millisecond)
	runtime.GC()
	<-timer.C
	total++
	return total
}

// dropTimers makes timers that nothing refers to once it returns.
//
//go:noinline
func dropTimers() {
	var timers []*time.Timer
	for i := range 300 {
		timers = append(timers, time.NewTimer(time.Hour))
		timers[i].Stop()
	}
}

// pressure checks that an allocation that does not fit frees dropped timers
// before the heap grows.
func pressure() int {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	before := m.HeapInuse
	dropTimers()
	runtime.ReadMemStats(&m)
	dropped := m.HeapInuse - before
	size := m.HeapSys - m.HeapInuse + 4096
	buf := make([]byte, size)
	runtime.ReadMemStats(&m)
	if m.HeapInuse-uint64(len(buf)) > before+dropped/2 {
		return 0
	}
	return 1
}

var finalized *time.Timer

// finalizedTimer drops a timer with a finalizer that keeps it.
//
//go:noinline
func finalizedTimer() {
	t := time.NewTimer(time.Hour)
	runtime.SetFinalizer(t, func(t *time.Timer) { finalized = t })
}

// finalizers checks that a timer a finalizer keeps still works.
func finalizers() int {
	finalizedTimer()
	runtime.GC()
	if finalized != nil {
		finalized.Reset(time.Millisecond)
		<-finalized.C
		finalized = nil
	}
	return 1
}

var cleaned int

// cleanedTimers drops timers with cleanups in heap memory that the finalizer
// bitmap did not cover when the bitmap was made.
//
//go:noinline
func cleanedTimers() {
	grow := make([][]byte, 64)
	for i := range grow {
		grow[i] = make([]byte, 64<<10)
	}
	for range 100 {
		t := time.NewTimer(time.Hour)
		runtime.AddCleanup(t, func(int) { cleaned++ }, 0)
	}
}

// cleanups checks that timers with cleanups are freed, after a finalizer.
func cleanups() int {
	cleaned = 0
	cleanedTimers()
	runtime.GC()
	return cleaned
}

var (
	weakTimer   weak.Pointer[time.Timer]
	weakCleaned int
)

// weakTimers drops a running timer with a weak pointer to it, and a stopped
// one whose cleanup reads that weak pointer, in the order given.
//
//go:noinline
func weakTimers(weakFirst bool) {
	if weakFirst {
		running := time.NewTimer(time.Hour)
		weakTimer = weak.Make(running)
	}
	stopped := time.NewTimer(time.Hour)
	stopped.Stop()
	runtime.AddCleanup(stopped, func(int) {
		if weakTimer.Value() == nil {
			weakCleaned++
		}
	}, 0)
	if !weakFirst {
		running := time.NewTimer(time.Hour)
		weakTimer = weak.Make(running)
	}
}

// weaks checks that a cleanup cannot reach a timer the same pass frees.
func weaks() int {
	weakCleaned = 0
	weakTimers(true)
	runtime.GC()
	weakTimers(false)
	runtime.GC()
	return weakCleaned
}

// unregisteredTimers drops timers whose finalizer or cleanup was removed, and
// one whose channel the program replaced.
//
//go:noinline
func unregisteredTimers() {
	for range 50 {
		t := time.NewTimer(time.Hour)
		runtime.SetFinalizer(t, func(*time.Timer) {})
		runtime.SetFinalizer(t, nil)
		u := time.NewTimer(time.Hour)
		runtime.AddCleanup(u, func(int) {}, 0).Stop()
	}
	t := time.NewTimer(time.Hour)
	t.C = nil
}

// unregistered checks that timers are freed without runtime.GC once nothing
// is registered on them.
func unregistered() int {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	before := m.HeapObjects
	unregisteredTimers()
	for range 200 {
		time.NewTimer(time.Hour)
	}
	runtime.ReadMemStats(&m)
	if m.HeapObjects > before+100 {
		return 0
	}
	return 1
}

// closures captures a pointer in a goroutine that outlives its creator.
func closures() int {
	result := make(chan int)
	spawn(result)
	return <-result
}

//go:noinline
func spawn(result chan int) {
	n := &node{value: 7}
	go func() {
		runtime.Gosched()
		result <- n.value
	}()
}

// panics recovers a panic inside a goroutine that holds pointers.
func panics() int {
	result := make(chan int)
	go func() {
		n := &node{value: 3}
		defer func() {
			recover()
			result <- n.value
		}()
		var p *node
		_ = p.value
	}()
	return <-result
}

// exitDeep calls Goexit depth calls down. Each call holds a new node in a
// local and in a stack array whose address is taken, and one call defers.
//
//go:noinline
func exitDeep(n *node, depth int, done chan int) {
	m := &node{next: n, value: depth}
	var pair [2]*node
	pair[0] = m
	keepPair(&pair)
	if depth == 0 {
		runtime.Goexit()
	}
	if depth == 2 {
		defer func() { done <- pair[1].value }()
	}
	exitDeep(m, depth-1, done)
}

//go:noinline
func keepPair(pair *[2]*node) {
	pair[1] = pair[0]
}

// goexits ends goroutines by Goexit deep in calls that hold references.
func goexits() int {
	done := make(chan int)
	total := 0
	for range 3 {
		go exitDeep(&node{}, 4, done)
		total += <-done
	}
	return total
}

// heapObjects counts heap objects without waiting for other goroutines.
func heapObjects() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapObjects
}

//go:noinline
func dropBlocking(started, release chan int) {
	runtime.SetFinalizer(&node{}, func(*node) {
		started <- 1
		<-release
	})
}

//go:noinline
func dropNodes(n int) {
	for range n {
		sink = &node{}
	}
	sink = nil
}

var sink *node

// blockingFinalizer frees on one goroutine while a finalizer on another
// waits. It returns how many dropped objects were not freed meanwhile.
func blockingFinalizer() int {
	started := make(chan int)
	release := make(chan int)
	go dropBlocking(started, release)
	<-started
	before := heapObjects()
	dropNodes(10)
	kept := int(heapObjects() - before)
	release <- 1
	return kept
}

var chainFinalized int

//go:noinline
func buildChain(n int) {
	var next *node
	for range n {
		next = &node{next: next}
		runtime.SetFinalizer(next, func(m *node) {
			chainFinalized++
			m.next = nil
		})
	}
	sink = next
}

//go:noinline
func dropChain(n int, done chan int) {
	buildChain(n)
	sink = nil
	done <- chainFinalized
}

// finalizerChain drops a chain of finalizers that each drop the next, on the
// small stack of a goroutine. The drain runs them in a loop, not nested.
func finalizerChain() int {
	chainFinalized = 0
	done := make(chan int)
	go dropChain(20000, done)
	return <-done
}

//go:noinline
func startFinalizedTimer(done, finalized chan int) {
	t := time.AfterFunc(time.Millisecond, func() { done <- 1 })
	runtime.SetFinalizer(t, func(*time.Timer) { finalized <- 1 })
}

// timerFinalizers drops timers whose last reference the scheduler holds. Their
// finalizers block, so they cannot run on the scheduler stack.
func timerFinalizers() int {
	done := make(chan int)
	finalized := make(chan int)
	for range 3 {
		startFinalizedTimer(done, finalized)
	}
	total := 0
	for range 3 {
		total += <-done
	}
	for range 3 {
		total += <-finalized
	}
	return total
}

// live counts heap objects once every other goroutine has exited. The
// scheduler frees an exited goroutine when it is back from it, and
// runtime.GC frees timers that only their own channels refer to.
func live() uint64 {
	for runtime.NumGoroutine() > 1 {
		runtime.Gosched()
	}
	runtime.Gosched()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapObjects
}

func main() {
	cases := []struct {
		name string
		run  func() int
	}{
		{"arguments", arguments},
		{"channels", channels},
		{"selects", selects},
		{"polls", polls},
		{"integers", integers},
		{"pulls", pulls},
		{"large", large},
		{"timers", timers},
		{"pressure", pressure},
		{"finalizers", finalizers},
		{"timer finalizers", timerFinalizers},
		{"blocking finalizer", blockingFinalizer},
		{"finalizer chain", finalizerChain},
		{"cleanups", cleanups},
		{"weaks", weaks},
		{"unregistered", unregistered},
		{"closures", closures},
		{"panics", panics},
		{"goexits", goexits},
	}
	// The first run fills the pool of goroutine stacks.
	for _, c := range cases {
		c.run()
	}
	for _, c := range cases {
		before := live()
		result := c.run()
		println(c.name, result, "left behind", live()-before)
	}
}
