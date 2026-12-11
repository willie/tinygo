//go:build gc.rc && scheduler.tasks

package runtime

import "unsafe"

// A finalizer or cleanup that the scheduler stack would run goes to a new
// goroutine instead, as it may block. These are counted, unlike rc.go.

func rcStartFinalizer(obj unsafe.Pointer, fn interface{}) {
	go rcCallFinalizer(obj, fn)
}

func rcStartCleanup(fn func()) {
	go rcCallCleanup(fn)
}
