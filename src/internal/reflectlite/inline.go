//go:build !gc.rc

package reflectlite

import "unsafe"

// scalarInlineLimit is the inlineLimit of every type that is not a pointer.
const scalarInlineLimit = unsafe.Sizeof(uintptr(0))

// inlineLimit is the size up to which an interface stores a value of type t
// in its value word itself.
func inlineLimit(t *RawType) uintptr {
	return unsafe.Sizeof(uintptr(0))
}
