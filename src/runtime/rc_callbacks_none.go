//go:build gc.rc && !scheduler.tasks

package runtime

import "unsafe"

// Without the tasks scheduler there is no scheduler stack, so these never run.

func rcStartFinalizer(obj unsafe.Pointer, fn interface{}) {
	rcCallFinalizer(obj, fn)
}

func rcStartCleanup(fn func()) {
	rcCallCleanup(fn)
}
