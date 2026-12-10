//go:build gc.rc

package runtime

// Reference counting on the block heap, called by code that transform/rc.go
// inserts. The count is in objHeader.next and holds the references beyond the first.

import (
	"internal/gclayout"
	"unsafe"
)

const rcEnabled = true

// Object layouts count in units of pointer alignment. See gc_precise.go.
const rcAlign = unsafe.Alignof(uintptr(0))

var (
	// rcDead lists objects whose count reached zero, linked through
	// objHeader.next. A list keeps a long chain of objects from recursing.
	rcDead    *objHeader
	rcFreeing bool
)

// rcObject returns the header and head block of the live heap object that
// addr points into. The header is nil if there is no such object.
func rcObject(addr uintptr) (*objHeader, gcBlock) {
	if !isOnHeap(addr) {
		return nil, 0
	}
	head := blockFromAddr(addr).findHead()
	if head.state() == blockStateFree {
		return nil, 0
	}
	return (*objHeader)(unsafe.Add(head.pointer(), bytesPerBlock-unsafe.Sizeof(objHeader{}))), head
}

// rcCounted is rcObject for a pointer that the compiler counts. Such a
// pointer into free memory is a freed object or an integer in a pointer word.
func rcCounted(p unsafe.Pointer) *objHeader {
	h, _ := rcObject(uintptr(p))
	if rcDebug && h == nil && isOnHeap(uintptr(p)) {
		runtimeFatal("rc: pointer to free memory")
	}
	return h
}

// rcRetain adds a reference to the object p points into, if any.
func rcRetain(p unsafe.Pointer) {
	if h := rcCounted(p); h != nil {
		h.next++
	}
}

// rcRelease drops a reference to the object p points into, if any, and frees
// the object when that was the last one.
func rcRelease(p unsafe.Pointer) {
	h := rcCounted(p)
	if h == nil {
		return
	}
	if h.next != 0 {
		h.next--
		return
	}
	h.next = uintptr(unsafe.Pointer(rcDead))
	rcDead = h
	if rcFreeing {
		return // the loop below is already running further up the stack
	}
	rcFreeing = true
	for rcDead != nil {
		h := rcDead
		rcDead = (*objHeader)(unsafe.Pointer(h.next))
		rcFree(h)
	}
	rcFreeing = false
}

// rcFree releases the pointers in a dead object and returns its blocks to the
// free list.
func rcFree(h *objHeader) {
	head := blockFromAddr(uintptr(unsafe.Pointer(h)))
	first := head.findStart()
	start := first.address()
	size := uintptr(unsafe.Pointer(h)) - start
	if h.layout.hasPointers() {
		for i := uintptr(0); i < size/rcAlign; i++ {
			if h.layout.isPointer(i) {
				rcRelease(*(*unsafe.Pointer)(unsafe.Pointer(start + i*rcAlign)))
			}
		}
	}
	if rcDebug {
		// Make a later use of this memory fail visibly.
		for i := uintptr(0); i < size; i++ {
			*(*byte)(unsafe.Pointer(start + i)) = 0xAA
		}
	}
	setBlockStates(first, head+1, 0)
	insertFreeRange(first.pointer(), uintptr(head-first+1))
}

// known reports whether the layout says where the pointers are. Memory that
// the tracing collector scans conservatively has no such layout.
func (layout gcLayout) known() bool {
	return layout != 0 && layout != gcLayout(gclayout.Conservative)
}

// hasPointers reports whether a known layout describes any pointers.
func (layout gcLayout) hasPointers() bool {
	return layout.known() && !layout.pointerFree()
}

// isPointer reports whether unit i of an object with this layout may hold a
// pointer. The layout repeats, as for an array.
func (layout gcLayout) isPointer(i uintptr) bool {
	if layout&1 != 0 {
		size := uintptr(layout>>1) & (1<<sizeFieldBits - 1)
		mask := uintptr(layout) >> (1 + sizeFieldBits)
		return mask>>(i%size)&1 != 0
	}
	layoutAddr := unsafe.Pointer(layout)
	size := *(*uintptr)(layoutAddr)
	i %= size
	bits := *(*byte)(unsafe.Add(layoutAddr, unsafe.Sizeof(uintptr(0))+i/8))
	return bits>>(i%8)&1 != 0
}

// rcLayoutAt returns the layout of the heap object p points into and the
// position of p in it. It reports false if there is no known layout.
func rcLayoutAt(p unsafe.Pointer) (layout gcLayout, offset uintptr, ok bool) {
	h, head := rcObject(uintptr(p))
	if h == nil || !h.layout.known() {
		return 0, 0, false
	}
	return h.layout, uintptr(p) - head.findStart().address(), true
}

// rcClear accounts for a memset of n bytes that is about to happen. It
// releases the pointers overwritten, if dst is in a heap object with a layout.
func rcClear(dst unsafe.Pointer, n uintptr) {
	layout, offset, ok := rcLayoutAt(dst)
	if !ok || layout.pointerFree() || offset%rcAlign != 0 {
		return
	}
	first := offset / rcAlign
	for i := uintptr(0); i < n/rcAlign; i++ {
		if layout.isPointer(first + i) {
			slot := (*unsafe.Pointer)(unsafe.Add(dst, i*rcAlign))
			old := *slot
			*slot = nil // rcRelease may free an object that points back here
			rcRelease(old)
		}
	}
}

// rcCopy accounts for a memmove or memcpy of n bytes that is about to happen.
// It retains the pointers being copied and releases the ones overwritten.
func rcCopy(dst, src unsafe.Pointer, n uintptr) {
	if n < rcAlign || dst == src {
		return
	}
	units := n / rcAlign
	dstLayout, dstOffset, dstKnown := rcLayoutAt(dst)
	srcLayout, srcOffset, srcKnown := rcLayoutAt(src)
	var layout gcLayout
	var offset uintptr
	release := true
	switch {
	case dstKnown && dstLayout.hasPointers():
		layout, offset = dstLayout, dstOffset
	case srcKnown && srcLayout.hasPointers():
		// A destination without pointers holds them as raw bytes. Nothing
		// releases those, which can leak but cannot free a live object.
		layout, offset, release = srcLayout, srcOffset, !dstKnown
	case dstKnown || srcKnown:
		return
	default:
		// Neither side has a layout. Retain what looks like a pointer and
		// release nothing, for the same reason.
		if uintptr(src)%rcAlign != 0 || uintptr(dst)%rcAlign != 0 {
			return
		}
		for i := uintptr(0); i < units; i++ {
			if h, _ := rcObject(*(*uintptr)(unsafe.Add(src, i*rcAlign))); h != nil {
				h.next++
			}
		}
		return
	}
	if offset%rcAlign != 0 {
		return
	}
	first := offset / rcAlign
	// Retain everything before releasing anything. The ranges may overlap.
	for i := uintptr(0); i < units; i++ {
		if layout.isPointer(first + i) {
			rcRetain(*(*unsafe.Pointer)(unsafe.Add(src, i*rcAlign)))
		}
	}
	if !release {
		return
	}
	for i := uintptr(0); i < units; i++ {
		if layout.isPointer(first + i) {
			rcRelease(*(*unsafe.Pointer)(unsafe.Add(dst, i*rcAlign)))
		}
	}
}
