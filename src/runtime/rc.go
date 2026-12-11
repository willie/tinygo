//go:build gc.rc

package runtime

// Reference counting on the block heap, called by code that transform/rc.go
// inserts. The count is in objHeader.next and holds the references beyond the first.

import (
	"internal/gclayout"
	"internal/task"
	"math/bits"
	"unsafe"
)

const rcEnabled = true

// Object layouts count in units of pointer alignment. See gc_precise.go.
const rcAlign = unsafe.Alignof(uintptr(0))

// The drain of the running goroutine. rcDead lists objects whose count
// reached zero, linked through objHeader.next, so a chain does not recurse.
var (
	rcDead    *objHeader
	rcFreeing bool
)

// rcSwapDrain exchanges the drain of the running goroutine with a saved one.
func rcSwapDrain(dead *uintptr, freeing *bool) {
	*dead, rcDead = uintptr(unsafe.Pointer(rcDead)), (*objHeader)(unsafe.Pointer(*dead))
	*freeing, rcFreeing = rcFreeing, *freeing
}

// The heap is split into chunks of rcChunk blocks. For each chunk whose last
// block is a tail, rcTable holds the start and head of the object there.
const rcChunk = 64

type rcChunkEntry struct {
	start, head gcBlock
}

// rcTable is at the end of the heap metadata, after the block states.
var rcTable unsafe.Pointer

func rcEntry(chunk gcBlock) *rcChunkEntry {
	return (*rcChunkEntry)(unsafe.Add(rcTable, uintptr(chunk)*unsafe.Sizeof(rcChunkEntry{})))
}

// rcFindHead is findHead in time independent of the object size. It reads
// the block states a word at a time to the end of the chunk of b, and then
// the table.
func rcFindHead(b gcBlock) gcBlock {
	const wordBlocks = gcBlock(unsafe.Sizeof(uintptr(0)) * blocksPerStateByte)
	const lowNibbles = ^uintptr(0) / 0xff * 0x0f
	last := b | (rcChunk - 1)
	head := gcBlock(0)
	// Each byte holds the head bits of four blocks in its low nibble and their
	// tail bits in its high nibble.
	for w := b &^ (wordBlocks - 1); w <= last && w < endBlock; w += wordBlocks {
		x := *(*uintptr)(unsafe.Add(metadataStart, w/blocksPerStateByte))
		if GOARCH == "mips" {
			x = uintptr(bits.ReverseBytes(uint(x)))
		}
		notTail := (^(x >> 4) | x) & lowNibbles
		if w < b {
			skip := b - w
			notTail &= ^uintptr(0) << (skip/blocksPerStateByte*8 + skip%blocksPerStateByte)
		}
		if notTail != 0 {
			bit := gcBlock(bits.TrailingZeros(uint(notTail)))
			head = w + bit/8*blocksPerStateByte + bit%8
			break
		}
		// Every block from b to the end of the chunk is a tail.
		if w+wordBlocks > last {
			head = rcEntry(last / rcChunk).head
		}
	}
	if rcDebug && head != b.walkToHead() {
		runtimeFatal("rc: wrong object head")
	}
	return head
}

// rcFindStart is findStart in time independent of the object size.
func rcFindStart(head gcBlock) gcBlock {
	start := head
	for first := head &^ (rcChunk - 1); start > first; {
		prev := start - 1
		if prev%blocksPerStateByte == blocksPerStateByte-1 && prev.stateByte() == blockStateByteAllTails {
			start -= blocksPerStateByte
			continue
		}
		if prev.state() != blockStateTail {
			break
		}
		start--
	}
	if start%rcChunk == 0 && start != 0 && (start-1).state() == blockStateTail {
		start = rcEntry(start/rcChunk - 1).start
	}
	if rcDebug && start != head.walkToStart() {
		runtimeFatal("rc: wrong object start")
	}
	return start
}

// rcNoteObject records a new object in the table, for each chunk whose last
// block is one of its tails.
func rcNoteObject(start, head gcBlock) {
	if rcDebug && rcFinalizable(head) {
		runtimeFatal("rc: a new object has the finalizable bit")
	}
	for last := start | (rcChunk - 1); last < head; last += rcChunk {
		*rcEntry(last / rcChunk) = rcChunkEntry{start, head}
	}
}

// rcHeapAddresses is calculateHeapAddresses with room for rcTable. Each chunk
// costs its blocks, its block states and one table entry.
func rcHeapAddresses() {
	const entrySize = unsafe.Sizeof(rcChunkEntry{})
	const chunkSize = rcChunk*bytesPerBlock + rcChunk/blocksPerStateByte + entrySize
	total := heapEnd - heapStart
	blocks := total / chunkSize * rcChunk
	// The last chunk may be partial. Keep room for its entry and alignment.
	if rest := total % chunkSize; rest > entrySize+rcAlign {
		blocks += (rest - entrySize - rcAlign) / (bytesPerBlock + 1)
	}
	endBlock = gcBlock(blocks)
	metadataStart = unsafe.Pointer(heapStart + blocks*bytesPerBlock)
	chunks := (blocks + rcChunk - 1) / rcChunk
	rcTable = unsafe.Pointer((heapEnd - chunks*entrySize) &^ (rcAlign - 1))
	if (gcAsserts || rcDebug) && uintptr(metadataStart)+(blocks+blocksPerStateByte-1)/blocksPerStateByte > uintptr(rcTable) {
		runtimeFatal("gc: metadata does not fit")
	}
}

// rcGrowMetadata moves the block states and rcTable after the heap grew.
func rcGrowMetadata(oldMetadataStart unsafe.Pointer, oldEndBlock gcBlock) {
	oldTable := rcTable
	rcHeapAddresses()
	// Both move up and may overlap their old places after a small growth,
	// so the table, which is higher, moves first.
	chunks := uintptr(oldEndBlock+rcChunk-1) / rcChunk
	memmove(rcTable, oldTable, chunks*unsafe.Sizeof(rcChunkEntry{}))
	states := uintptr(oldEndBlock+blocksPerStateByte-1) / blocksPerStateByte
	memmove(metadataStart, oldMetadataStart, states)
	// The rest of the new states may lie where the old table was.
	memzero(unsafe.Add(metadataStart, states), uintptr(endBlock+blocksPerStateByte-1)/blocksPerStateByte-states)
}

// rcObject returns the header and head block of the live heap object that
// addr points into. The header is nil if there is no such object.
func rcObject(addr uintptr) (*objHeader, gcBlock) {
	if !isOnHeap(addr) {
		return nil, 0
	}
	head := blockFromAddr(addr).findHead()
	// Memory from allocManual is in the mark state. It lives until free.
	if state := head.state(); state == blockStateFree || state == blockStateMark {
		return nil, 0
	}
	return rcHeader(head), head
}

// rcFreed reports whether addr points into free heap memory. Memory from
// allocManual is not counted but is live, so a stale pointer into it passes.
func rcFreed(addr uintptr) bool {
	return isOnHeap(addr) && blockFromAddr(addr).state() == blockStateFree
}

// rcCounted is rcObject for a pointer that the compiler counts. Such a
// pointer into free memory is a freed object or an integer in a pointer word.
func rcCounted(p unsafe.Pointer) *objHeader {
	h, _ := rcObject(uintptr(p))
	if rcDebug && h == nil && rcFreed(uintptr(p)) {
		runtimeFatal("rc: pointer to free memory")
	}
	return h
}

// rcRetain adds a reference to the object p points into, if any.
func rcRetain(p unsafe.Pointer) {
	// The check is inlined, so a pointer to the stack or a global costs no call.
	if !isOnHeap(uintptr(p)) {
		return
	}
	if h := rcCounted(p); h != nil {
		h.next++
	}
}

// rcRelease drops a reference to the object p points into, if any, and frees
// the object when that was the last one.
func rcRelease(p unsafe.Pointer) {
	// The check is inlined where the compiler releases a held value.
	if isOnHeap(uintptr(p)) {
		rcReleasePointer(p)
	}
}

//go:noinline
func rcReleasePointer(p unsafe.Pointer) {
	if h := rcCounted(p); h != nil {
		rcReleaseObject(h)
	}
}

// rcReleaseObject drops a reference to the object with header h.
func rcReleaseObject(h *objHeader) {
	if h.next != 0 {
		h.next--
		return
	}
	if weakHandles != nil {
		rcDying(h)
	}
	h.next = uintptr(unsafe.Pointer(rcDead))
	rcDead = h
	rcPending++
	rcDrain()
}

// rcInObject reports whether the word at slot lies in the object with head
// block head. Such a word pointing into its own object is not a reference.
func rcInObject(slot uintptr, head gcBlock) bool {
	// A slot below heapStart wraps around to a block above any head.
	b := gcBlock((slot - heapStart) / bytesPerBlock)
	if b >= head {
		return b == head
	}
	if (head - 1).state() != blockStateTail {
		return false
	}
	return b.findHead() == head
}

// rcRetainAt retains p for the memory word at slot, unless p points into the
// object that holds slot.
func rcRetainAt(slot, p unsafe.Pointer) {
	if isOnHeap(uintptr(p)) {
		rcRetainHeapAt(slot, p)
	}
}

//go:noinline
func rcRetainHeapAt(slot, p unsafe.Pointer) {
	h, head := rcObject(uintptr(p))
	if rcDebug && h == nil && rcFreed(uintptr(p)) {
		runtimeFatal("rc: pointer to free memory")
	}
	if h != nil && !rcInObject(uintptr(slot), head) {
		h.next++
	}
}

// rcReleaseAt is rcRelease for the memory word at slot, which held p.
func rcReleaseAt(slot, p unsafe.Pointer) {
	if isOnHeap(uintptr(p)) {
		rcReleaseHeapAt(slot, p)
	}
}

//go:noinline
func rcReleaseHeapAt(slot, p unsafe.Pointer) {
	h, head := rcObject(uintptr(p))
	if rcDebug && h == nil && rcFreed(uintptr(p)) {
		runtimeFatal("rc: pointer to free memory")
	}
	if h != nil && !rcInObject(uintptr(slot), head) {
		rcReleaseObject(h)
	}
}

// rcDying clears the weak pointers to an object whose count reached zero.
// Making a weak pointer marks the object as finalizable.
//
//go:noinline
func rcDying(h *objHeader) {
	if head := blockFromAddr(uintptr(unsafe.Pointer(h))); rcFinalizable(head) {
		rcClearWeak(head.findStart().address())
		if finalizers == nil && cleanups == nil {
			// rcDrain will not call rcFinalize, which clears the bit.
			finalizerBitClear(head.address())
		}
	}
}

// rcDrain frees the objects on the rcDead list, after running their
// finalizers and cleanups.
func rcDrain() {
	if rcFreeing {
		return // the loop below is already running further up the stack
	}
	rcFreeing = true
	for rcDead != nil {
		h := rcDead
		rcDead = (*objHeader)(unsafe.Pointer(h.next))
		if (finalizers == nil && cleanups == nil) || !rcFinalize(h) {
			rcFree(h)
		}
		rcPending--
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
				slot := unsafe.Pointer(start + i*rcAlign)
				rcReleaseAt(slot, *(*unsafe.Pointer)(slot))
			}
		}
	}
	if rcDebug {
		// Make a later use of this memory fail visibly.
		for i := uintptr(0); i < size; i++ {
			*(*byte)(unsafe.Pointer(start + i)) = 0xAA
		}
	}
	// rcDrain skips rcFinalize, which clears the bit, once no finalizer or
	// cleanup is left. The next object in these blocks must not have it.
	if rcFinalizable(head) {
		finalizerBitClear(head.address())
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
	rcClearUnits(dst, n/rcAlign, layout, offset/rcAlign)
}

// rcClearUnits sets the pointers in units words at dst to nil and releases
// them. Unit i of dst is unit first+i of the layout.
func rcClearUnits(dst unsafe.Pointer, units uintptr, layout gcLayout, first uintptr) {
	// A finalizer may store into this memory, so nothing is freed until the
	// rcDrain call that follows the clear.
	freeing := rcFreeing
	rcFreeing = true
	for i := uintptr(0); i < units; i++ {
		if layout.isPointer(first + i) {
			slot := (*unsafe.Pointer)(unsafe.Add(dst, i*rcAlign))
			old := *slot
			*slot = nil
			rcReleaseAt(unsafe.Pointer(slot), old)
		}
	}
	rcFreeing = freeing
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
			slot := uintptr(dst) + i*rcAlign
			if h, head := rcObject(*(*uintptr)(unsafe.Add(src, i*rcAlign))); h != nil && !rcInObject(slot, head) {
				h.next++
			}
		}
		return
	}
	if offset%rcAlign != 0 {
		return
	}
	rcCopyUnits(dst, src, units, layout, offset/rcAlign, release)
}

// rcCopyUnits retains the pointers in units words at src and, if release is
// set, releases the ones at dst. Unit i is unit first+i of the layout.
func rcCopyUnits(dst, src unsafe.Pointer, units uintptr, layout gcLayout, first uintptr, release bool) {
	// Retain everything before releasing anything. The ranges may overlap.
	for i := uintptr(0); i < units; i++ {
		if layout.isPointer(first + i) {
			rcRetainAt(unsafe.Add(dst, i*rcAlign), *(*unsafe.Pointer)(unsafe.Add(src, i*rcAlign)))
		}
	}
	if !release {
		return
	}
	// The copy has not happened yet, so nothing is freed until the rcDrain
	// call that follows it.
	freeing := rcFreeing
	rcFreeing = true
	for i := uintptr(0); i < units; i++ {
		if layout.isPointer(first + i) {
			slot := unsafe.Add(dst, i*rcAlign)
			rcReleaseAt(slot, *(*unsafe.Pointer)(slot))
		}
	}
	rcFreeing = freeing
}

// rcMemzero clears n bytes of elements with the given layout. Unlike rcClear
// it releases their pointers wherever dst is, also outside the heap.
func rcMemzero(dst unsafe.Pointer, n uintptr, layout unsafe.Pointer) {
	switch l := parseGCLayout(layout); {
	case !l.known():
		rcClear(dst, n)
	case !l.pointerFree():
		rcClearUnits(dst, n/rcAlign, l, 0)
	}
	memzero(dst, n)
	rcDrain()
}

// rcMemmove moves n bytes of elements with the given layout. Unlike rcCopy
// it counts their pointers wherever dst and src are, also outside the heap.
func rcMemmove(dst, src unsafe.Pointer, n uintptr, layout unsafe.Pointer) {
	switch l := parseGCLayout(layout); {
	case !l.known():
		rcCopy(dst, src, n)
	case !l.pointerFree() && dst != src:
		rcCopyUnits(dst, src, n/rcAlign, l, 0, true)
	}
	memmove(dst, src, n)
	rcDrain()
}

// rcRetainC and rcReleaseC let C code keep a pointer to a Go object after the
// call that passed it returns.
//
//export tinygo_retain
func rcRetainC(p unsafe.Pointer) { rcRetain(p) }

//export tinygo_release
func rcReleaseC(p unsafe.Pointer) { rcRelease(p) }

// rcRegisterFinalizer sets or with a nil fn removes the finalizer of an
// object. It runs when the last reference to the object goes.
func rcRegisterFinalizer(obj unsafe.Pointer, fn interface{}) {
	h, head := rcObject(uintptr(obj))
	if h == nil {
		return
	}
	for prev := &finalizers; *prev != nil; prev = &(*prev).next {
		n := *prev
		if blockFromAddr(decodeFinalizerPtr(n.obj)).findHead() == head {
			// Freeing the entry releases the pointers in it.
			*prev = n.next
			n.next = nil
			rcRelease(unsafe.Pointer(n))
			break
		}
	}
	if fn == nil {
		rcUnregistered(head)
		return
	}
	rcRetain((*_interface)(unsafe.Pointer(&fn)).value)
	finalizers = &finalizerEntry{next: finalizers, obj: encodeFinalizerPtr(uintptr(obj)), fn: fn}
	rcMarkFinalizable(head)
}

// rcAddCleanup implements AddCleanup. The cleanup runs when the object is freed.
func rcAddCleanup(obj unsafe.Pointer, fn func()) *cleanupEntry {
	h, head := rcObject(uintptr(obj))
	if h == nil {
		return nil
	}
	rcRetain(rcFuncContext(fn))
	entry := &cleanupEntry{next: cleanups, obj: encodeFinalizerPtr(uintptr(obj)), fn: fn, listed: true}
	if cleanups != nil {
		cleanups.prev = uintptr(unsafe.Pointer(entry))
	}
	cleanups = entry
	numCleanups++
	rcMarkFinalizable(head)
	return entry
}

// rcStopCleanup drops the references of a cleanup that left the list. The
// list held one to the entry and the entry one to the closure of fn.
func rcStopCleanup(entry *cleanupEntry, fn func()) {
	if h, head := rcObject(decodeFinalizerPtr(entry.obj)); h != nil {
		rcUnregistered(head)
	}
	rcRelease(rcFuncContext(fn))
	rcRelease(unsafe.Pointer(entry))
}

// rcUnregistered clears the finalizable bit of an object that has no
// finalizer, cleanup or weak pointer left, so that the cycle collector need
// not keep it.
func rcUnregistered(head gcBlock) {
	if rcFinalizable(head) && !rcKept(head.pointer(), false) {
		finalizerBitClear(head.address())
	}
}

// rcFuncContext returns the closure context of a function value, which is
// its first word.
func rcFuncContext(fn func()) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&fn))
}

// rcMarkFinalizable sets the bit that makes rcRelease look for the finalizer
// and cleanups of the object.
func rcMarkFinalizable(head gcBlock) {
	if n := finalizerBitsShortfall(); n != 0 {
		old := unsafe.Pointer(unsafe.SliceData(finalizerBits))
		adoptFinalizerBits(make([]byte, n))
		rcRelease(old)
	}
	if len(rcHeldBits) < len(finalizerBits) {
		old := rcHeldBits
		rcHeldBits = make([]byte, len(finalizerBits))
		copy(rcHeldBits, old)
		rcRelease(unsafe.Pointer(unsafe.SliceData(old)))
	}
	finalizerBitSet(head.address())
}

// rcFinalize runs the finalizer or else the cleanups of an object that has no
// references left. It reports whether a finalizer ran.
func rcFinalize(h *objHeader) bool {
	head := blockFromAddr(uintptr(unsafe.Pointer(h)))
	if !rcFinalizable(head) {
		return false
	}
	for prev := &finalizers; *prev != nil; prev = &(*prev).next {
		n := *prev
		obj := decodeFinalizerPtr(n.obj)
		if blockFromAddr(obj).findHead() != head {
			continue
		}
		// The finalizer may keep the object, so it is alive during the call.
		*prev = n.next
		n.next = nil
		h.next = 0
		// The object may live on, without a finalizer.
		rcUnregistered(head)
		if task.Current() == nil {
			rcStartFinalizer(unsafe.Pointer(obj), n.fn)
		} else {
			rcCallFinalizer(unsafe.Pointer(obj), n.fn)
		}
		rcRelease(unsafe.Pointer(n))
		rcRelease(unsafe.Pointer(obj))
		return true
	}
	finalizerBitClear(head.address())
	for n := cleanups; n != nil; {
		if blockFromAddr(decodeFinalizerPtr(n.obj)).findHead() != head {
			n = n.next
			continue
		}
		// The cleanup may add or stop cleanups, so start over after it.
		fn := n.fn
		rcRetain(rcFuncContext(fn))
		stopCleanup(n)
		if task.Current() == nil {
			rcStartCleanup(fn)
		} else {
			rcCallCleanup(fn)
		}
		rcRelease(rcFuncContext(fn))
		n = cleanups
	}
	return false
}

// A release during an unwind can run them, so they run apart from the panic
// and from the defer frames of their caller.
func rcCallFinalizer(obj unsafe.Pointer, fn interface{}) {
	deferFrame, unwinding := rcUserStart()
	callFinalizer(obj, fn)
	rcUserEnd(deferFrame, unwinding)
}

func rcCallCleanup(fn func()) {
	deferFrame, unwinding := rcUserStart()
	fn()
	rcUserEnd(deferFrame, unwinding)
}

func rcUserStart() (deferFrame unsafe.Pointer, unwinding bool) {
	if t := task.Current(); t != nil {
		deferFrame, t.DeferFrame = t.DeferFrame, nil
	}
	task.SetRCCalls(task.RCCalls() + 1)
	return deferFrame, pauseUnwind()
}

func rcUserEnd(deferFrame unsafe.Pointer, unwinding bool) {
	resumeUnwind(unwinding)
	task.SetRCCalls(task.RCCalls() - 1)
	if t := task.Current(); t != nil {
		t.DeferFrame = deferFrame
	}
}

// rcCheckUnwind ends the program, as in Go, if a panic or Goexit that lands
// on frame (nil leaves the goroutine) leaves a finalizer or cleanup.
func rcCheckUnwind(frame *deferFrame, message interface{}, state panicState) {
	if frame != nil || task.RCCalls() == 0 {
		return
	}
	if state&panicTrue != 0 {
		printstring("panic: ")
		printitf(message)
		printnl()
	}
	runtimeFatal("panic or Goexit leaves a finalizer or cleanup")
}

// A timer with a channel and the channel point to each other, and to the
// paused node of the timer. rcCollectTimers frees such a group once nothing
// else refers to it. It runs from runtime.GC, when the number of these timers
// has doubled since the last run, and before an allocation grows the heap.
var (
	rcTimerList  uintptr // *timeTimer, linked through timer.rcNext
	rcTimerCount int
	rcTimerLimit int
)

// rcTimerAdded registers a timer that has a channel.
func rcTimerAdded(t *timeTimer) {
	t.timer.rcNext = rcTimerList
	rcTimerList = uintptr(unsafe.Pointer(t))
	rcTimerCount++
	if rcTimerCount >= rcTimerLimit {
		rcCollectTimers(false)
	}
}

// rcCollectTimers frees the timers that only their channel and paused node
// refer to, together with the channel and the node. Without callbacks it
// keeps a group that has a finalizer, cleanup or weak pointer, so it runs no
// user code. It counts as a collection, so pools drop their items.
func rcCollectTimers(callbacks bool) {
	gcLock.Lock()
	gcNumGC++
	gcLock.Unlock()
	mask := lockTimers()
	ageTimerNodes()
	unlockTimers(mask)
	// Every group is cut apart before anything is freed, so its weak
	// pointers are cleared before any cleanup runs.
	freeing := rcFreeing
	rcFreeing = true
	for p := &rcTimerList; *p != 0; {
		t := (*timeTimer)(unsafe.Pointer(*p))
		if !rcTimerUnused(t, callbacks) {
			p = &t.timer.rcNext
			continue
		}
		*p = t.timer.rcNext
		rcTimerCount--
		if n := t.timer.pausedNode; n != nil {
			t.timer.pausedNode = nil
			if n.timer == &t.timer {
				n.timer = nil
				rcRelease(unsafe.Pointer(t))
			}
			rcRelease(unsafe.Pointer(n))
		}
		c := (*channel)((*[2]unsafe.Pointer)(unsafe.Pointer(&t.timer.arg))[1])
		c.timer = nil
		rcRelease(unsafe.Pointer(t))
	}
	rcFreeing = freeing
	rcTimerLimit = max(2*rcTimerCount, 16)
	rcDrain()
}

// rcTimerUnused reports whether every reference to t, its channel and its
// paused node comes from one of the three, and the group may be freed.
func rcTimerUnused(t *timeTimer, callbacks bool) bool {
	if t.timer.node != nil || t.timer.blocked != 0 {
		return false // waiting in a timer heap, or a receive waits for it
	}
	// The callback argument holds the channel even if the program changed C.
	c := (*channel)((*[2]unsafe.Pointer)(unsafe.Pointer(&t.timer.arg))[1])
	if c == nil || c.timer != &t.timer {
		return false
	}
	n := t.timer.pausedNode
	// The channel is in t.timer.arg and, unless the program changed it, in C.
	inner := uintptr(1)
	if t.c == unsafe.Pointer(c) {
		inner++
	}
	if rcRefs(unsafe.Pointer(c)) != inner {
		return false
	}
	// The timer is in c.timer and in the timer field of its paused node.
	inner = 1
	if n != nil {
		if rcRefs(unsafe.Pointer(n)) != 1 {
			return false
		}
		if n.timer == &t.timer {
			inner++
		}
	}
	if rcRefs(unsafe.Pointer(t)) != inner {
		return false
	}
	// Registrations are looked up last, as that walks their lists.
	return !rcKept(unsafe.Pointer(t), callbacks) && !rcKept(unsafe.Pointer(c), callbacks) && (n == nil || !rcKept(unsafe.Pointer(n), callbacks))
}

// rcKept reports whether the timer collector must keep the object p points
// into. A finalizer could keep a group whose links are cut, as in Go a cycle
// with a finalizer is kept. Without callbacks, a cleanup or weak pointer keeps
// it too. The finalizer bit, which all three set, is only a filter.
func rcKept(p unsafe.Pointer, callbacks bool) bool {
	head := blockFromAddr(uintptr(p)).findHead()
	if !rcFinalizable(head) {
		return false
	}
	if rcHasFinalizer(head) {
		return true
	}
	if callbacks {
		return false
	}
	for n := cleanups; n != nil; n = n.next {
		if blockFromAddr(decodeFinalizerPtr(n.obj)).findHead() == head {
			return true
		}
	}
	return weakHandles[head.findStart().address()] != nil
}

// rcFinalizable reports whether the object has the bit that a finalizer,
// cleanup or weak pointer sets.
func rcFinalizable(head gcBlock) bool {
	i := finalizerBitIndex(head.address())
	// A bit is set only where the bitmap covers the heap.
	return i/8 < uintptr(len(finalizerBits)) && finalizerBits[i/8]&(1<<(i%8)) != 0
}

// rcHasFinalizer reports whether the object has a finalizer.
func rcHasFinalizer(head gcBlock) bool {
	for n := finalizers; n != nil; n = n.next {
		if blockFromAddr(decodeFinalizerPtr(n.obj)).findHead() == head {
			return true
		}
	}
	return false
}

// rcRefs returns the number of references to the live object p points into.
func rcRefs(p unsafe.Pointer) uintptr {
	return rcCounted(p).next + 1
}

// rcFrame starts the record that a function holding references links into
// the chain of its goroutine. The compiler adds the slots after it.
type rcFrame struct {
	prev   *rcFrame
	unwind func(*rcFrame)
}

// rcSaveFrames notes in a defer frame the frames of the running goroutine
// that a panic landing there keeps. The compiler calls it before setupDeferFrame.
func rcSaveFrames(frame *deferFrame) {
	frame.RCFrames = uintptr(task.RCFrames())
}

// rcUnwind releases what the frames of the running goroutine inside keep
// hold, for a panic or Goexit that skips them. Goexit keeps none.
func rcUnwind(keep uintptr) {
	for {
		f := (*rcFrame)(task.RCFrames())
		if f == nil || uintptr(unsafe.Pointer(f)) == keep {
			return
		}
		task.SetRCFrames(unsafe.Pointer(f.prev))
		f.unwind(f)
	}
}

// rcPending counts the objects of all goroutines whose count reached zero and
// that are not yet freed. Their count words link them instead.
var rcPending int

// A group of objects that refer to each other keeps their counts above zero
// when nothing else refers to them. rcCollectCycles finds such groups by trial
// deletion and frees them. During it, the top bits of a count word mark an
// object as reached, and then as garbage. Counts stay far below them.
const (
	rcReached = 1 << (8*unsafe.Sizeof(uintptr(0)) - 1)
	rcGarbage = rcReached >> 1
	rcCount   = rcGarbage - 1
)

// rcHeldBits marks, by block like finalizerBits, the objects whose last
// reference the cycle collector kept because only garbage referred to them
// and freeing them would run user code. runtime.GC releases it.
var rcHeldBits []byte

// rcCallbacks is the argument of the running rcCollectCycles.
var rcCallbacks bool

// What rcEdges does to each object that an object refers to.
const (
	rcSubtract = iota
	rcAdd
	rcMark
	rcCut
)

// The marking keeps objects to scan here. When it is full, it rescans the heap.
var (
	rcMarkStack    [64]*objHeader
	rcMarkDepth    int
	rcMarkOverflow bool
)

// rcHeader returns the header of the object whose head block is head.
func rcHeader(head gcBlock) *objHeader {
	return (*objHeader)(unsafe.Add(head.pointer(), bytesPerBlock-unsafe.Sizeof(objHeader{})))
}

// rcEdges applies op to every object that the object with header h refers to,
// through the words that rcFree releases.
func rcEdges(h *objHeader, head gcBlock, op int) {
	if !h.layout.hasPointers() {
		return
	}
	start := head.findStart().address()
	units := (uintptr(unsafe.Pointer(h)) - start) / rcAlign
	for i := uintptr(0); i < units; i++ {
		if !h.layout.isPointer(i) {
			continue
		}
		slot := (*uintptr)(unsafe.Pointer(start + i*rcAlign))
		t, thead := rcObject(*slot)
		if t == nil || thead == head {
			continue
		}
		switch op {
		case rcSubtract:
			if rcDebug && t.next == 0 {
				runtimeFatal("rc: fewer counts than references")
			}
			t.next--
		case rcAdd:
			t.next++
		case rcMark:
			rcReach(t)
		case rcCut:
			*slot = 0
			switch {
			case t.next != 0:
				t.next--
			case rcCallbacks:
				// Only garbage referred to this kept object. It is freed too,
				// as in Go, once the garbage is listed.
				t.next = rcReached
			default:
				// Freeing it would run user code, so keep its last reference.
				i := finalizerBitIndex(thead.address())
				rcHeldBits[i/8] |= 1 << (i % 8)
			}
		}
	}
}

// rcReach marks an object as reached and queues it to be scanned.
func rcReach(h *objHeader) {
	if h.next&rcReached != 0 {
		return
	}
	h.next |= rcReached
	if rcMarkDepth == len(rcMarkStack) {
		rcMarkOverflow = true
		return
	}
	rcMarkStack[rcMarkDepth] = h
	rcMarkDepth++
}

// rcScanMarked scans the queued objects, and the heap again until no reached
// object was left unqueued.
func rcScanMarked() {
	for {
		for rcMarkDepth > 0 {
			rcMarkDepth--
			h := rcMarkStack[rcMarkDepth]
			rcEdges(h, blockFromAddr(uintptr(unsafe.Pointer(h))), rcMark)
		}
		if !rcMarkOverflow {
			return
		}
		rcMarkOverflow = false
		for b := gcBlock(0); b < endBlock; b++ {
			if b.state() == blockStateHead && rcHeader(b).next&rcReached != 0 {
				rcEdges(rcHeader(b), b, rcMark)
				for rcMarkDepth > 0 {
					rcMarkDepth--
					h := rcMarkStack[rcMarkDepth]
					rcEdges(h, blockFromAddr(uintptr(unsafe.Pointer(h))), rcMark)
				}
			}
		}
	}
}

// rcCollectCycles frees the groups of objects that only refer to each other.
// A group with a finalizer is kept, as in Go. Without callbacks it runs no
// user code and no map code: it keeps an object with a finalizer, cleanup or
// weak pointer, and holds the last reference of one that only garbage refers
// to. It does nothing while an object waits to be freed, as its count word is
// a link. Until the counts are restored it calls no counted code.
func rcCollectCycles(callbacks bool) {
	if rcPending != 0 {
		return
	}
	rcCallbacks = callbacks
	// Count the references themselves, not those beyond the first, and take
	// away the ones from heap objects. What is left comes from outside.
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() == blockStateHead {
			rcHeader(b).next++
		}
	}
	// With callbacks, the references that earlier collections held go too.
	for i := uintptr(0); callbacks && i < uintptr(len(rcHeldBits)); i++ {
		for bit := uintptr(0); rcHeldBits[i] != 0 && bit < 8; bit++ {
			if rcHeldBits[i]&(1<<bit) != 0 {
				rcHeldBits[i] &^= 1 << bit
				rcHeader(gcBlock(i*8+bit)).next--
			}
		}
	}
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() == blockStateHead {
			rcEdges(rcHeader(b), b, rcSubtract)
		}
	}
	// Mark what the references from outside and the registrations reach.
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() != blockStateHead {
			continue
		}
		if h := rcHeader(b); h.next != 0 || !callbacks && rcFinalizable(b) {
			rcReach(h)
		}
	}
	for n := finalizers; n != nil; n = n.next {
		if h, _ := rcObject(decodeFinalizerPtr(n.obj)); h != nil {
			rcReach(h)
		}
	}
	rcScanMarked()
	// Restore the counts, and mark the rest as garbage.
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() == blockStateHead {
			rcEdges(rcHeader(b), b, rcAdd)
		}
	}
	found := false
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() != blockStateHead {
			continue
		}
		h := rcHeader(b)
		if h.next&rcReached != 0 && h.next&rcCount == 0 {
			// A finalizer kept it, and only the dropped held reference.
			h.next = rcReached
			found = true
		} else if h.next&rcReached != 0 {
			h.next = h.next&rcCount - 1
		} else {
			h.next |= rcGarbage
			found = true
		}
	}
	if !found {
		return
	}
	for p := &rcTimerList; *p != 0; {
		t := (*timeTimer)(unsafe.Pointer(*p))
		if h, _ := rcObject(*p); h.next&rcGarbage != 0 {
			*p = t.timer.rcNext
			rcTimerCount--
			continue
		}
		p = &t.timer.rcNext
	}
	// Cut the references of the garbage, which leaves each count at zero,
	// and then list it to be freed. No object waited before.
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() == blockStateHead && rcHeader(b).next&rcGarbage != 0 {
			rcEdges(rcHeader(b), b, rcCut)
		}
	}
	for b := gcBlock(0); b < endBlock; b++ {
		if b.state() != blockStateHead {
			continue
		}
		h := rcHeader(b)
		if h.next != rcGarbage && h.next != rcReached {
			if rcDebug && h.next&(rcGarbage|rcReached) != 0 {
				runtimeFatal("rc: cycle referred to from outside")
			}
			continue
		}
		if rcDebug && h.next == rcReached && !callbacks {
			runtimeFatal("rc: collection without callbacks frees a registered object")
		}
		h.next = uintptr(unsafe.Pointer(rcDead))
		rcDead = h
		rcPending++
	}
	// Clear all the weak pointers before anything is freed.
	freeing := rcFreeing
	rcFreeing = true
	if weakHandles != nil {
		for h := rcDead; h != nil; h = (*objHeader)(unsafe.Pointer(h.next)) {
			rcDying(h)
		}
	}
	rcFreeing = freeing
	rcDrain()
}
