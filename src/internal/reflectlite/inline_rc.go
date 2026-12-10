//go:build gc.rc

package reflectlite

import "unsafe"

// scalarInlineLimit is the inlineLimit of every type that is not a pointer.
const scalarInlineLimit = 0

// inlineLimit is the size up to which an interface stores a value of type t
// in its value word itself. With -gc=rc only pointers are stored there.
func inlineLimit(t *RawType) uintptr {
	switch t.Kind() {
	case Pointer, UnsafePointer, Chan, Map:
		return unsafe.Sizeof(uintptr(0))
	}
	return scalarInlineLimit
}
