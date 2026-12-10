//go:build !gc.rc

package reflectlite

import "unsafe"

func typedMemcpy(t *RawType, dst, src unsafe.Pointer, size uintptr) {
	memcpy(dst, src, size)
}

func typedMemmove(t *RawType, dst, src unsafe.Pointer, size uintptr) {
	memmove(dst, src, size)
}

func typedMemzero(t *RawType, ptr unsafe.Pointer, size uintptr) {
	memzero(ptr, size)
}
