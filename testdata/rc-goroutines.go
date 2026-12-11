package main

// Tests reference counting (-gc=rc) with goroutines. Each case prints its
// result and the number of heap objects it left behind.

import (
	"iter"
	"runtime"
	"sync"
	"unsafe"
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

// live counts heap objects once every other goroutine has exited. The
// scheduler frees an exited goroutine when it is back from it.
func live() uint64 {
	for runtime.NumGoroutine() > 1 {
		runtime.Gosched()
	}
	runtime.Gosched()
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
		{"closures", closures},
		{"panics", panics},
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
