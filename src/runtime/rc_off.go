//go:build !gc.rc

package runtime

import "unsafe"

const rcEnabled = false

func rcSetFinalizer(obj, finalizer interface{}) {}

func rcAddCleanup(obj unsafe.Pointer, fn func()) *cleanupEntry { return nil }

func rcStopCleanup(entry *cleanupEntry, fn func()) {}

func rcMemmove(dst, src unsafe.Pointer, n uintptr, layout unsafe.Pointer) {
	memmove(dst, src, n)
}

func rcMemzero(dst unsafe.Pointer, n uintptr, layout unsafe.Pointer) {
	memzero(dst, n)
}

func rcTimerAdded(t *timeTimer) {}

func rcCollectTimers(callbacks bool) {}

func rcCollectCycles(callbacks bool) {}

func rcUnwind(keep uintptr) {}

func rcCheckUnwind(frame *deferFrame, message interface{}, state panicState) {}
