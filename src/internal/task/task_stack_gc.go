//go:build (scheduler.tasks && !gc.rc) || scheduler.cores

package task

import (
	"internal/gclayout"
	"unsafe"
)

// The collector frees the stack of a goroutine once nothing refers to it.
const hasReleasableStack = false

type stackData struct{}

func newStackData(size uintptr, args unsafe.Pointer) stackData { return stackData{} }

func allocStack(size uintptr) unsafe.Pointer {
	return runtime_alloc(size, gclayout.Conservative.AsPtr())
}

func (s *state) release() {}

func (s *state) releaseArgs() {}
