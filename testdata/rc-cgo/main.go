package main

// Tests the C boundary of reference counting (-gc=rc). A finalizer shows when
// each object is freed.

/*
#include "main.h"
*/
import "C"

import (
	"runtime"
	"unsafe"
)

type box struct{ value int }

func newBox(value int) *box {
	b := &box{value: value}
	runtime.SetFinalizer(b, func(b *box) { println("freed", b.value) })
	return b
}

//go:noinline
func give() {
	C.keep(unsafe.Pointer(newBox(42)))
}

//export makeBox
func makeBox(value C.int) unsafe.Pointer {
	return unsafe.Pointer(newBox(int(value)))
}

//export boxValue
func boxValue(p unsafe.Pointer) C.int {
	return C.int((*box)(p).value)
}

var held *box

// boxSame and heldBox return a pointer they did not create. C owns the result.
//
//export boxSame
func boxSame(p unsafe.Pointer) unsafe.Pointer {
	return p
}

//export heldBox
func heldBox() unsafe.Pointer {
	return unsafe.Pointer(held)
}

//go:noinline
func borrow() {
	held = newBox(5)
	println("borrow", C.borrow())
}

//go:noinline
func cleanup() {
	b := &box{value: 1}
	runtime.AddCleanup(b, func(name string) { println("cleanup", name) }, "ran")
	stopped := runtime.AddCleanup(b, func(name string) { println("cleanup", name) }, "stopped")
	stopped.Stop()
}

// peek holds a reference to the box until it returns.
//
//go:noinline
func peek() int {
	return (*box)(C.kept()).value
}

func main() {
	give()
	println("C keeps", peek())
	C.drop()
	println("C dropped it")
	println("roundtrip", C.roundtrip())
	borrow()
	held = nil
	cleanup()
	println("done")
}
