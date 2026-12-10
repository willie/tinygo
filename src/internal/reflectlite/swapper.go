package reflectlite

import "unsafe"

// Some of code here has been copied from the Go sources:
//   https://github.com/golang/go/blob/go1.15.2/src/reflect/swapper.go
// It has the following copyright note:
//
// 		Copyright 2016 The Go Authors. All rights reserved.
// 		Use of this source code is governed by a BSD-style
// 		license that can be found in the LICENSE file.

func Swapper(slice interface{}) func(i, j int) {
	v := ValueOf(slice)
	if v.Kind() != Slice {
		panic(&ValueError{Method: "Swapper"})
	}

	// Just return Nop func if nothing to swap.
	if v.Len() < 2 {
		return func(i, j int) {}
	}

	typ := v.typecode.elem()
	size := typ.Size()

	header := (*sliceHeader)(v.value)
	// The buffer has the layout of an element so the GC sees its pointers.
	tmp := alloc(size, typ.gcLayout())

	return func(i, j int) {
		if uint(i) >= uint(header.len) || uint(j) >= uint(header.len) {
			panic("reflect: slice index out of range")
		}
		val1 := unsafe.Add(header.data, uintptr(i)*size)
		val2 := unsafe.Add(header.data, uintptr(j)*size)
		typedMemcpy(typ, tmp, val1, size)
		typedMemcpy(typ, val1, val2, size)
		typedMemcpy(typ, val2, tmp, size)
	}
}
