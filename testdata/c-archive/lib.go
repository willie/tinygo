package main

// A Go library for the C program in the c directory.

import "C"

import (
	"os"
	"runtime"
	"unsafe"
)

type box struct{ value int }

var state string

func init() {
	state = "initialized"
}

//export hello
func hello() {
	println("Go is", state, "with", len(os.Args), "argument")
}

// makeBox returns a reference that C gives up with tinygo_release.
//
//export makeBox
func makeBox(value C.int) unsafe.Pointer {
	b := &box{value: int(value)}
	runtime.SetFinalizer(b, func(b *box) { println("freed", b.value) })
	return unsafe.Pointer(b)
}

//export boxValue
func boxValue(p unsafe.Pointer) C.int {
	return C.int((*box)(p).value)
}

func main() {}
