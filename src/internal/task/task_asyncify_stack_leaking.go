//go:build scheduler.asyncify && gc.leaking

package task

import "unsafe"

func newStack(size uintptr) unsafe.Pointer {
	return runtime_alloc(size, stackLayout())
}
