//go:build scheduler.tasks && gc.rc

package task

import "unsafe"

// With -gc=rc, pointers into a goroutine stack are not counted. A stack is
// pointer-free memory that only the stack pool frees.
const hasReleasableStack = true

type stackData struct {
	size uintptr
}

func newStackData(size uintptr) stackData { return stackData{size} }

func newStack(size uintptr) unsafe.Pointer {
	return runtime_allocManual(size)
}

//go:linkname runtime_allocManual runtime.allocManual
func runtime_allocManual(size uintptr) unsafe.Pointer

// release puts the stack of an exited task back in the pool.
func (s *state) release() {
	base := uintptr(unsafe.Pointer(s.canaryPtr))
	s.canaryPtr = nil
	releaseStack(base, s.stackData.size)
}
