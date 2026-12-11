# `-gc=rc`: what is left

`-gc=rc` replaces the tracing collector with reference counting. An object
is freed when its last reference goes away, and finalizers run at that
moment. C code can keep a Go object alive with `tinygo_retain` and
`tinygo_release`, and `-buildmode=c-archive` writes a static library and a C
header.

    tinygo build -gc=rc -scheduler=none -o app ./cmd/app
    tinygo build -gc=rc -scheduler=none -buildmode=c-archive -o libfoo.a ./foo
    tinygo run -gc=rc -scheduler=none -tags rcdebug main.go

`-tags rcdebug` makes a bad count or a use of freed memory a fatal error.

The compiler pass is `transform/rc.go`. The runtime is `src/runtime/rc.go`
and `src/runtime/rc_weak.go`. Program tests are `testdata/rc.go`,
`testdata/rc-cgo` and `testdata/c-archive`.

## Rules a program sees

- Memory owns one reference for each pointer stored in it.
- A pointer a function loaded or got from a call stays alive until the
  function returns. Setting a local variable to nil frees nothing before
  then.
- A pointer from an object into itself is not counted, so such an object is
  freed normally. `strings.Builder` is one.
- A cycle of two or more objects is never freed. Make one link a
  `weak.Pointer` to break it.
- Finalizers and cleanups run on the caller that dropped the last reference,
  before the memory is reused. A weak pointer reads nil from the moment the
  count reaches zero.

## Limits

### Goroutines

`-gc=rc` requires `-scheduler=none`. `go` statements, channels that block,
and `tinygo test` (the testing package starts goroutines) do not work. See
"Goroutines" below for what adding them takes.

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

### Panics

A panic that leaves a function skips the releases at its return, so the
references that function held are leaked.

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
| Map insert | about 350 ns | about 40 ns |
| Map lookup | about 5x the instructions | |
| Map range | about 17x to 20x the instructions | |

Open:

- **Maps.** `src/runtime/hashmap.go` is counted like user code. Each insert
  still does about 36 retain and release pairs on pointers the function
  already holds (bucket loads, the loop's phis) and about 5 typed copies.
  Removing them needs a rule in the pass for not holding a load or phi whose
  base object is already held.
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

None of this has been tried. It is what the design implies.

**Cooperative schedulers (`tasks`, `asyncify`).** One thread runs Go and
switches only at known points, so counts stay plain integers. What needs
work:

- The compiler's goroutine start code and the scheduler (`internal/task`,
  channels, `sync`) have never been through the pass. They are counted like
  user code, and each needs tests for leaks and early frees.
- The pass rejects `invoke` instructions and has no path for a function that
  never returns. A goroutine that ends by `runtime.Goexit` or a panic leaks
  what its frames held.
- A goroutine that blocks forever keeps everything its frames hold. The
  tracing collector has the same behavior.
- Freeing is not reentrant today: `rcDrain` and the bulk operations set one
  global flag while they run. A finalizer that blocks would switch
  goroutines with the flag set, and every free on other goroutines would
  wait for it. Finalizers need to run on their own goroutine, or the flag
  needs to be per goroutine.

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
  none.
- **Destruction is deterministic.** Finalizers and cleanups run at a known
  point on a known goroutine. Memory use follows the program instead of the
  collector's pacing, and there are no collection pauses.
- **Locals live longer.** A reference lasts until the function returns, not
  until its last use.
- **Every pointer store and load does work.** The collector charges for
  allocation and a write barrier during marking. Counting charges on each
  pointer copy, all the time. The table above shows the size of it.
- **Concurrency is where it does not fit.** Go shares memory between
  goroutines that can be preempted anywhere. Counting that safely needs
  atomic counts and an answer to the load and retain race above.
- **C interop gets simpler.** Objects do not move and C can hold a
  reference, so the cgo rules against keeping Go pointers are not needed.

Reference counting is not a garbage collector. Nothing scans memory, and
nothing finds garbage that the counts miss.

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
