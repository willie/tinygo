//go:build gc.rc

package runtime

import (
	"internal/reflectlite"
	"unsafe"
)

// rcSetFinalizer implements SetFinalizer. It is not in rc.go because the
// values that reflectlite returns to it have to be counted.
func rcSetFinalizer(obj, finalizer interface{}) {
	if reflectlite.ValueOf(obj).Kind() != reflectlite.Pointer {
		runtimeFatal("runtime.SetFinalizer: first argument is not a pointer")
	}
	if finalizer != nil && reflectlite.ValueOf(finalizer).Kind() != reflectlite.Func {
		runtimeFatal("runtime.SetFinalizer: second argument is not a function")
	}
	if ptr := (*_interface)(unsafe.Pointer(&obj)).value; ptr != nil {
		rcRegisterFinalizer(ptr, finalizer)
	}
}
