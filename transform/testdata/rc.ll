target datalayout = "e-m:e-p:32:32-i64:64-v128:64:128-a:0:32-n32-S64"
target triple = "armv7m-none-eabi"

define ptr @runtime.alloc(i32 %size, ptr %layout, ptr %context) #0 {
  ret ptr null
}

define void @runtime.rcRetain(ptr %p, ptr %context) #0 {
  ret void
}

define void @runtime.rcRelease(ptr %p, ptr %context) #0 {
  ret void
}

define void @runtime.rcRetainAt(ptr %slot, ptr %p, ptr %context) #0 {
  ret void
}

define void @runtime.rcReleaseAt(ptr %slot, ptr %p, ptr %context) #0 {
  ret void
}

define void @runtime.rcCopy(ptr %dst, ptr %src, i32 %n, ptr %context) #0 {
  ret void
}

define void @runtime.rcClear(ptr %dst, i32 %n, ptr %context) #0 {
  ret void
}

define void @runtime.rcDrain(ptr %context) #0 {
  ret void
}

declare void @external(ptr)

; The result points into the object of %p on every path, so it is borrowed.
define internal ptr @main.field(ptr %p, i1 %c, ptr %context) {
entry:
  br i1 %c, label %a, label %b

a:
  %f = getelementptr inbounds i8, ptr %p, i32 4
  ret ptr %f

b:
  ret ptr null
}

; It may free and one path returns a loaded pointer, so the result is owned.
define internal ptr @main.loaded(ptr %p, i1 %c, ptr %context) {
entry:
  call void @external(ptr null)
  br i1 %c, label %a, label %b

a:
  %f = getelementptr inbounds i8, ptr %p, i32 4
  ret ptr %f

b:
  %l = load ptr, ptr %p, align 4
  ret ptr %l
}

; Its address is taken, so a caller may expect an owned result.
define internal ptr @main.indirect(ptr %p, ptr %context) {
  ret ptr %p
}

@main.fn = global ptr @main.indirect

; It passes itself as an argument, so its address is taken.
define internal ptr @main.passed(ptr %p, ptr %f, ptr %context) {
  %r = call ptr @main.passed(ptr %p, ptr @main.passed, ptr undef)
  ret ptr %p
}

; C may call it, and C expects an owned result.
define ptr @main.exported(ptr %p, ptr %context) {
  ret ptr %p
}

; It frees nothing, so it is not instrumented and its result is borrowed.
define internal ptr @main.get(ptr %p, ptr %context) {
  %l = load ptr, ptr %p, align 4
  ret ptr %l
}

; A call that does not return does not make a function free.
define internal ptr @main.checked(ptr %p, ptr %context) {
entry:
  %isnil = icmp eq ptr %p, null
  br i1 %isnil, label %throw, label %ok

throw:
  call void @external(ptr null)
  unreachable

ok:
  %l = load ptr, ptr %p, align 4
  ret ptr %l
}

; The call that does not return is passed a pointer it may free and use.
define internal ptr @main.throws(ptr %p, ptr %context) {
entry:
  %l = load ptr, ptr %p, align 4
  %isnil = icmp eq ptr %l, null
  br i1 %isnil, label %ok, label %throw

throw:
  call void @external(ptr %l)
  unreachable

ok:
  ret ptr %l
}

; The borrowed result of field is not held. The owned results of loaded,
; indirect and exported are. The phi and the result of checked are stored
; before anything frees, so they are not held.
define void @main.caller(ptr %p, i1 %c, ptr %context) {
entry:
  %f = call ptr @main.field(ptr %p, i1 %c, ptr undef)
  %l = call ptr @main.loaded(ptr %p, i1 %c, ptr undef)
  %i = call ptr @main.indirect(ptr %p, ptr undef)
  %e = call ptr @main.exported(ptr %p, ptr undef)
  br i1 %c, label %a, label %b

a:
  br label %b

b:
  %phi = phi ptr [ %f, %entry ], [ %l, %a ]
  store ptr %phi, ptr %p, align 4
  %g = call ptr @main.checked(ptr %p, ptr undef)
  store ptr %g, ptr %p, align 4
  ret void
}

; %a is used before anything may free, so it is not held. %b is used after a
; call that may free, %g after a store, and %d by a call that may free.
define void @main.window(ptr %p, ptr %q, ptr %context) {
  %a = load ptr, ptr %p, align 4
  %av = load i32, ptr %a, align 4
  %b = load ptr, ptr %p, align 4
  call void @external(ptr null)
  %bv = load i32, ptr %b, align 4
  %g = call ptr @main.get(ptr %p, ptr undef)
  store ptr null, ptr %q, align 4
  %gv = load i32, ptr %g, align 4
  %d = call ptr @main.get(ptr %p, ptr undef)
  call void @external(ptr %d)
  ret void
}

; Walking a list frees nothing, so neither the phi nor the load is held.
define void @main.walk(ptr %n, ptr %context) {
entry:
  br label %loop

loop:
  %cur = phi ptr [ %n, %entry ], [ %next, %body ]
  %done = icmp eq ptr %cur, null
  br i1 %done, label %exit, label %body

body:
  %next = load ptr, ptr %cur, align 4
  br label %loop

exit:
  call void @external(ptr null)
  ret void
}

; The body may free, so %cur is held. %other is held with it, because a phi
; is held after all phis of its block. %next only goes to the phi.
define void @main.walkFreeing(ptr %n, ptr %context) {
entry:
  br label %loop

loop:
  %cur = phi ptr [ %n, %entry ], [ %next, %body ]
  %other = phi ptr [ %n, %entry ], [ %cur, %body ]
  %done = icmp eq ptr %cur, %other
  br i1 %done, label %exit, label %body

body:
  call void @external(ptr null)
  %next = load ptr, ptr %cur, align 4
  br label %loop

exit:
  ret void
}

; Of the functions whose address is taken, those of the type of %f free
; nothing and that of the type of %g may free.
define internal i1 @main.equal(ptr %a, ptr %b, ptr %context) {
  %eq = icmp eq ptr %a, %b
  ret i1 %eq
}

define internal void @main.drop(ptr %a, ptr %context) {
  call void @external(ptr %a)
  ret void
}

@main.equalFn = global ptr @main.equal
@main.dropFn = global ptr @main.drop

define void @main.pointers(ptr %p, ptr %f, ptr %g, ptr %context) {
  %a = load ptr, ptr %p, align 4
  %eq = call i1 %f(ptr %a, ptr %a, ptr undef)
  %av = load i32, ptr %a, align 4
  %b = load ptr, ptr %p, align 4
  call void %g(ptr null, ptr undef)
  %bv = load i32, ptr %b, align 4
  ret void
}

; The alloca moves to the start of the entry block, ahead of the counting code
; inserted for the store, so that it stays a fixed-size alloca.
define void @main.late(ptr %p, ptr %q, ptr %context) {
  store ptr %q, ptr %p, align 4
  %slot = alloca ptr, align 4
  store ptr %q, ptr %slot, align 4
  call void @external(ptr %slot)
  ret void
}

; The loaded pointer is held across the call. Its slot's reference becomes
; the result's, so it is neither retained nor released at the return.
define ptr @main.handOver(ptr %p, ptr %context) {
  %l = load ptr, ptr %p, align 4
  call void @external(ptr null)
  ret ptr %l
}

; Only one of the two copies of the held pointer takes the slot's reference.
; The pointer into the object is another value, so it is retained.
define { ptr, ptr, ptr } @main.handOverTwice(ptr %p, ptr %context) {
  %l = load ptr, ptr %p, align 4
  call void @external(ptr null)
  %inner = getelementptr inbounds i8, ptr %l, i32 4
  %r0 = insertvalue { ptr, ptr, ptr } undef, ptr %l, 0
  %r1 = insertvalue { ptr, ptr, ptr } %r0, ptr %l, 1
  %r2 = insertvalue { ptr, ptr, ptr } %r1, ptr %inner, 2
  ret { ptr, ptr, ptr } %r2
}

; A pointer taken from a held aggregate takes the slot of its leaf.
define ptr @main.handOverField(ptr %p, ptr %context) {
  %l = load { ptr, i32 }, ptr %p, align 4
  call void @external(ptr null)
  %f = extractvalue { ptr, i32 } %l, 0
  ret ptr %f
}

attributes #0 = { "tinygo-norc" }
