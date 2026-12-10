//go:build gc.rc

package reflectlite

import "unsafe"

// The typed copies count the pointers in values of type t with its layout,
// which the runtime does not have for memory outside the heap.

func typedMemcpy(t *RawType, dst, src unsafe.Pointer, size uintptr) {
	rcMemmove(dst, src, size, t.gcLayout())
}

func typedMemmove(t *RawType, dst, src unsafe.Pointer, size uintptr) {
	rcMemmove(dst, src, size, t.gcLayout())
}

func typedMemzero(t *RawType, ptr unsafe.Pointer, size uintptr) {
	rcMemzero(ptr, size, t.gcLayout())
}

//go:linkname rcMemmove runtime.rcMemmove
func rcMemmove(dst, src unsafe.Pointer, n uintptr, layout unsafe.Pointer)

//go:linkname rcMemzero runtime.rcMemzero
func rcMemzero(dst unsafe.Pointer, n uintptr, layout unsafe.Pointer)
