# `-gc=rc`: what is left

`-gc=rc` replaces the tracing collector with reference counting. An object
is freed when its last reference goes away, and finalizers run at that
moment. C code can keep a Go object alive with `tinygo_retain` and
`tinygo_release`, and `-buildmode=c-archive` writes a static library and a C
header.

    tinygo build -gc=rc -scheduler=none -o app ./cmd/app
    tinygo build -gc=rc -scheduler=none -buildmode=c-archive -o libfoo.a ./foo
    tinygo run -gc=rc -scheduler=tasks -tags rcdebug main.go

`-tags rcdebug` makes a bad count or a use of freed memory a fatal error.

The compiler pass is `transform/rc.go`. The runtime is `src/runtime/rc.go`
and `src/runtime/rc_weak.go`. Program tests are `testdata/rc.go`,
`testdata/rc-goroutines.go`, `testdata/rc-cgo` and `testdata/c-archive`.

## Rules a program sees

- Memory owns one reference for each pointer stored in it.
- A pointer a function loaded or got from a call stays alive at least until
  its last use. If something between the two could free an object (a pointer
  store, a copy, a call to a function that might free), it stays alive until
  the function returns. Setting a local variable to nil frees nothing.
- A function that frees nothing (no pointer stores, copies, or calls to
  functions that might) is not counted, and returns pointers without a
  reference. A call through a function pointer is assumed to reach a function
  of its type whose address the program takes. Calling a function through a
  pointer of another type, with `unsafe`, breaks this.
- An exported function always returns an owned reference to C.
- A pointer from an object into itself is not counted, so such an object is
  freed normally. `strings.Builder` is one.
- A cycle of two or more objects is never freed. Make one link a
  `weak.Pointer` to break it.
- Finalizers and cleanups run on the caller that dropped the last reference,
  before the memory is reused. A weak pointer reads nil from the moment the
  count reaches zero.
- A panic or `runtime.Goexit` that leaves a finalizer or cleanup ends the
  program, as in Go.

## Limits

### Goroutines

`-gc=rc` works with `-scheduler=none` and `-scheduler=tasks`. It rejects
`asyncify` (the default on wasm), `threads` and `cores`. `tinygo test`
needs `-scheduler=tasks`. See "Goroutines" below.

### Cycles

Cycles in the standard library leak. Found so far:

| Package | Cycle |
| --- | --- |
| `container/list` | elements point to each other and to the list |
| `container/ring` | the ring |
| `text/template/parse` | each node points to its tree, the tree to its nodes |
| `text/template` | template, shared state, name map, template |

Parsing one small template leaves 46 objects. Setting `Tree.Root` to nil
before dropping the tree leaves none. Nobody has gone through the rest of
the standard library for cycles.

A timer with a channel (`After`, `NewTimer`, `NewTicker`) and its channel
point to each other. The runtime keeps a list of these timers and frees one
once nothing else refers to it, its channel or its paused node. It walks the
list from `runtime.GC`, when the number of such timers has doubled since the
last walk, and before an allocation that does not fit grows the heap. Each
walk counts as a collection, so `sync.Pool` drops its items. A timer waiting
in the timer queue, or one with a receive blocked on it, is kept. So is one
with a finalizer, as in Go a cycle with a finalizer is. Only `runtime.GC`
frees a timer with a cleanup or a weak pointer, so the other walks run no
user code.

### Panics

With the default `setjmp` unwinding, a panic or `runtime.Goexit` jumps past
the returns of the functions in between. Each such function links a record
of what it holds into a list for its goroutine, and the runtime releases the
records it jumps past. With `explicit` unwinding a panic returns through
each function, which releases at its return as usual.

### Values

- A value in an interface that is not a pointer costs an allocation, even
  when it fits in a pointer word.
- A value with more than 1024 pointers cannot be stored or loaded as one
  value. Arrays that large are copied by layout where the compiler knows how
  (clear, copy, append, map values); other uses are a compile error.
- Memory without a pointer layout (some `unsafe` uses) is counted on a best
  guess: it can leak, it does not free early.

### C and Objective-C

- Archives and the [goobjc](https://github.com/willie/goobjc) bridge are
  macOS only.
- One thread at a time may be inside Go.
- Strings and structs do not cross to C by value.
- Objective-C methods with float or struct arguments need a C shim.
- On riscv64 and wasm an exported function does not widen small integers the
  way clang expects. On macOS it does.

## Speed

Measured on an Apple Silicon Mac at `-opt=2`.

| Operation | `-gc=rc` | `-gc=precise` |
| --- | --- | --- |
| Allocate and free a small object | 12 ns | 12 to 13 ns |
| Store a pointer into the heap | 3.3 ns | under 1 ns |
| Store a pointer into the middle of a 64000-element slice | 8 ns | under 1 ns |
| Map insert, maps of 8 to 100000 `int` keys | 65 to 170 ns | 15 to 53 ns |
| Map lookup | 17 to 37 ns | 10 to 27 ns |
| Map range, per element | 21 to 32 ns | 5 to 7 ns |

Open:

- **Maps.** `src/runtime/hashmap.go` is counted like user code. What is
  left is pointers held across calls that might free: slot addresses passed
  to the typed copies of keys and values, the bucket loop's phis in
  `hashmapSet`, and the key's hash function when it hashes strings.
- **Stores.** The self-pointer check costs 1.5 ns on each heap store.
- **Weak pointers.** While any weak pointer is alive, every free costs 5 to
  7% more. Weak pointers to many different offsets of one object are
  searched in a list, which is quadratic (20000 of them took 860 ms).
- **Map lookups** with pointer values clear the result before each call, so
  a lookup in a nil map releases the previous result. A hit then writes it
  again.
- **Memory.** The table that finds an object from an interior pointer takes
  about 0.8% of the heap.

## Not tested

- AVR builds, but nothing has run on hardware.
- Heap growth near the 4 GB wasm limit.
- `allocManual` memory (C `malloc` on wasm and baremetal) together with weak
  pointers.

## Goroutines

**`tasks`.** One thread runs Go and switches only at known points, so counts
stay plain integers.

- A `go` statement retains the goroutine's arguments. The goroutine releases
  them when its function returns.
- Stacks are pointer-free memory that is not counted. The stack of an exited
  goroutine goes to a pool and is reused only as a stack, so a stale pointer
  into it never reaches another object. Stacks never go back to the heap.
- The last frames of an exiting goroutine never return, so they hold no
  references.
- A channel receive lands in a stack slot of the element type. The slot is
  cleared before each receive, which releases what the last one left there.

What is left:

- A goroutine that blocks forever keeps everything its frames hold. The
  tracing collector has the same behavior.
- Freeing is not reentrant: `rcDrain` and the bulk operations set one global
  flag while they run. A finalizer that blocks switches goroutines with the
  flag set, and frees on other goroutines wait for it.
- With `explicit` or `none` unwinding, `runtime.Goexit` leaks what the frames
  it skips hold.
- The unwind records keep held pointers in memory, so LLVM cannot keep them
  in registers in a function that makes calls.

**`asyncify`.** Rejected. A trial run leaked what the frames of exited
goroutines held, which Asyncify unwinds and never rewinds, and hit a pointer
to freed memory on a panic path in `testdata/channel.go`.

**Threads and multiple cores (`threads`, `cores`).** This is a larger change:

- Counts become atomic. Each retain and release then costs several times
  what it does now.
- The dead list, the weak pointer table and the object lookup table need
  locks or per-thread copies.
- Loading a pointer from shared memory and retaining it is two steps.
  Another thread can store over that word and free the object in between. A
  data race that Go today limits to a wrong value becomes a use of freed
  memory. Swift has the same rule: unsynchronized access to shared
  references is undefined. The known ways around it (deferred counting,
  biased counting, a lock per slot) all cost speed or memory.

## What this means for ordinary Go

This is a judgment, not a measurement.

The language does not change. A program compiles as before. What changes is
behavior Go leaves to the collector:

- **Cycles leak.** Go code is written on the assumption that they do not.
  Parent and child links, caches and observer lists are everywhere, in the
  standard library too. A drop-in replacement for the collector would need a
  backup cycle collector, as CPython and Nim's ORC have. This branch has
  none, apart from the one for timers.
- **Destruction is deterministic.** Finalizers and cleanups run at a known
  point on a known goroutine. Memory use follows the program instead of the
  collector's pacing, and there are no collection pauses.
- **Locals may live longer.** A reference lasts until the function returns
  when something between its load and its last use might free.
- **Pointer stores and many loads do work.** The collector charges for
  allocation and a write barrier during marking. Counting charges on each
  pointer store, and on each load held across a possible free, all the time.
  The table above shows the size of it.
- **Concurrency is where it does not fit.** Go shares memory between
  goroutines that can be preempted anywhere. Counting that safely needs
  atomic counts and an answer to the load and retain race above.
- **C interop gets simpler.** Objects do not move and C can hold a
  reference, so the cgo rules against keeping Go pointers are not needed.

It fits small programs that run on one thread, which is what TinyGo builds:
microcontrollers, wasm modules, and Go libraries called from C, Swift or
Rust. There, predictable frees matter more than throughput.

It does not fit the standard `go` toolchain. Programs built with it run many
goroutines on many cores and create cycles freely, and they rely on the
garbage collector for both.

## Where the work is

- TinyGo: branch `rc-pass` of [willie/tinygo](https://github.com/willie/tinygo).
  There is no pull request against tinygo-org/tinygo.
- Objective-C bridge: [willie/goobjc](https://github.com/willie/goobjc).
