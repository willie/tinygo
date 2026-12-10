package main

// This file exports nothing, so the C function below stays out of the header.

/*
static int widen(signed char c) { return c; }
*/
import "C"

func widen(value int) int {
	return int(C.widen(C.schar(value)))
}
