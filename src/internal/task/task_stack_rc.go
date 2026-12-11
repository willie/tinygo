//go:build scheduler.tasks && gc.rc

package task

import "unsafe"

// With -gc=rc, pointers into a goroutine stack are not counted. A stack is
// pointer-free memory that only the stack pool frees.
const hasReleasableStack = true

type stackData struct {
	size uintptr
	args unsafe.Pointer // the goroutine releases them when its function returns
}

func newStackData(size uintptr, args unsafe.Pointer) stackData { return stackData{size, args} }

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

// releaseArgs releases the arguments of a goroutine that ends by Goexit,
// which skips the release when its function returns.
func (s *state) releaseArgs() {
	runtime_rcRelease(s.stackData.args)
}

//go:linkname runtime_rcRelease runtime.rcRelease
func runtime_rcRelease(p unsafe.Pointer)
