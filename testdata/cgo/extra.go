package main

// Make sure CGo supports multiple files.

// #include "test.h"
// int fortytwo(void);
// static float headerfunc_static(float a) { return a - 1; }
// static void headerfunc_void(int a, int *ptr) { *ptr = a; }
// static inline int headerfunc_inline(int a) { return a + 1; }
// static const char *headerfunc_pointer(void) { return "pointer"; }
import "C"

func headerfunc_2() {
	// Call headerfunc_static that is different from the headerfunc_static in
	// the main.go file.
	// The upstream CGo implementation does not handle this case correctly.
	println("static headerfunc 2:", C.headerfunc_static(5))

	// Test function without return value.
	var n C.int
	C.headerfunc_void(3, &n)
	println("static headerfunc void:", n)

	// Test inline functions and functions that return a pointer.
	println("static headerfunc inline:", C.headerfunc_inline(3))
	println("static headerfunc pointer:", C.GoString(C.headerfunc_pointer()))

	// anonymous structs and enums in multiple Go files
	var _ C.teststruct
	var _ C.testenum
}
