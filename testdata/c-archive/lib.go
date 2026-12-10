package main

// A Go library for the C program in the c directory.

/*
typedef struct { int x, y; } point;
*/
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

// narrow returns a small integer, which C expects to be sign extended.
//
//export narrow
func narrow(value C.int) int8 {
	return int8(value)
}

// widen passes a small integer to C, which expects the same.
//
//export widen8
func widen8(value C.int) C.int {
	return C.int(widen(int(value)))
}

// first returns a byte, which is uint8_t in C.
//
//export first
func first(b byte, r rune) byte {
	return b + byte(r)
}

// C gets no declaration of these, their types work differently in C.
//
//export name
func name() string { return "box" }

//export origin
func origin() C.point { return C.point{} }

func main() {}
