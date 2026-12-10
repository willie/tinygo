//go:build gc.rc

package runtime

// Weak pointers for -gc=rc. Unlike rc.go this file is counted by the pass, so
// the handles and the map that holds them are ordinary counted objects.

import "unsafe"

// weakHandle is what a weak.Pointer points to. ptr is the target, as an
// integer so that it is not a reference, or 0 once the target is freed.
type weakHandle struct {
	ptr  uintptr
	next *weakHandle
}

// weakHandles maps the start of each object that has weak pointers to their
// handles, one per distinct pointer into it.
var weakHandles map[uintptr]*weakHandle

//go:linkname registerWeakPointer weak.runtime_registerWeakPointer
func registerWeakPointer(ptr unsafe.Pointer) unsafe.Pointer {
	start := uintptr(ptr)
	h, head := rcObject(start)
	if h != nil {
		start = head.findStart().address()
	}
	for n := weakHandles[start]; n != nil; n = n.next {
		if n.ptr == uintptr(ptr) {
			return unsafe.Pointer(n)
		}
	}
	if weakHandles == nil {
		weakHandles = make(map[uintptr]*weakHandle)
	}
	n := &weakHandle{ptr: uintptr(ptr), next: weakHandles[start]}
	weakHandles[start] = n
	if h != nil {
		// rcRelease only looks for the weak pointers of finalizable objects.
		rcMarkFinalizable(head)
	}
	return unsafe.Pointer(n)
}

//go:linkname makeStrongFromWeak weak.runtime_makeStrongFromWeak
func makeStrongFromWeak(u unsafe.Pointer) unsafe.Pointer {
	return unsafe.Pointer((*weakHandle)(u).ptr)
}

// rcClearWeak clears the weak pointers to the object at start, whose count
// just reached zero. rcRelease calls it before anything else can run.
func rcClearWeak(start uintptr) {
	n := weakHandles[start]
	if n == nil {
		return
	}
	delete(weakHandles, start)
	if len(weakHandles) == 0 {
		weakHandles = nil // a map keeps the memory of its largest size
	}
	for n != nil {
		next := n.next
		n.ptr = 0
		n.next = nil
		n = next
	}
}
