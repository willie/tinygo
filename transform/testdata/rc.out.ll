target datalayout = "e-m:e-p:32:32-i64:64-v128:64:128-a:0:32-n32-S64"
target triple = "armv7m-none-eabi"

@main.fn = global ptr @main.indirect
@main.equalFn = global ptr @main.equal
@main.dropFn = global ptr @main.drop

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

define internal ptr @main.field(ptr %p, i1 %c, ptr %context) {
entry:
  br i1 %c, label %a, label %b

a:                                                ; preds = %entry
  %f = getelementptr inbounds i8, ptr %p, i32 4
  ret ptr %f

b:                                                ; preds = %entry
  ret ptr null
}

define internal ptr @main.loaded(ptr %p, i1 %c, ptr %context) {
entry:
  call void @external(ptr null)
  br i1 %c, label %a, label %b

a:                                                ; preds = %entry
  %f = getelementptr inbounds i8, ptr %p, i32 4
  call void @runtime.rcRetain(ptr %f, ptr undef)
  ret ptr %f

b:                                                ; preds = %entry
  %l = load ptr, ptr %p, align 4
  call void @runtime.rcRetain(ptr %l, ptr undef)
  ret ptr %l
}

define internal ptr @main.indirect(ptr %p, ptr %context) {
  call void @runtime.rcRetain(ptr %p, ptr undef)
  ret ptr %p
}

define internal ptr @main.passed(ptr %p, ptr %f, ptr %context) {
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %r = call ptr @main.passed(ptr %p, ptr @main.passed, ptr null)
  %rc.prev = load ptr, ptr %rc.slot, align 4
  store ptr %r, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.prev, ptr undef)
  call void @runtime.rcRetain(ptr %p, ptr undef)
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  ret ptr %p
}

define ptr @main.exported(ptr %p, ptr %context) {
  call void @runtime.rcRetain(ptr %p, ptr undef)
  ret ptr %p
}

define internal ptr @main.get(ptr %p, ptr %context) {
  %l = load ptr, ptr %p, align 4
  ret ptr %l
}

define internal ptr @main.checked(ptr %p, ptr %context) {
entry:
  %isnil = icmp eq ptr %p, null
  br i1 %isnil, label %throw, label %ok

throw:                                            ; preds = %entry
  call void @external(ptr null)
  unreachable

ok:                                               ; preds = %entry
  %l = load ptr, ptr %p, align 4
  ret ptr %l
}

define internal ptr @main.throws(ptr %p, ptr %context) {
entry:
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %l = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %l, %rc.prev
  %0 = select i1 %rc.same, ptr null, ptr %l
  call void @runtime.rcRetain(ptr %0, ptr undef)
  %1 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %l, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %1, ptr undef)
  %isnil = icmp eq ptr %l, null
  br i1 %isnil, label %ok, label %throw

throw:                                            ; preds = %entry
  call void @external(ptr %l)
  unreachable

ok:                                               ; preds = %entry
  ret ptr %l
}

define void @main.caller(ptr %p, i1 %c, ptr %context) {
entry:
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %rc.slot1 = alloca ptr, align 4
  store ptr null, ptr %rc.slot1, align 4
  %rc.slot3 = alloca ptr, align 4
  store ptr null, ptr %rc.slot3, align 4
  %f = call ptr @main.field(ptr %p, i1 %c, ptr null)
  %l = call ptr @main.loaded(ptr %p, i1 %c, ptr null)
  %rc.prev = load ptr, ptr %rc.slot, align 4
  store ptr %l, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.prev, ptr undef)
  %i = call ptr @main.indirect(ptr %p, ptr null)
  %rc.prev2 = load ptr, ptr %rc.slot1, align 4
  store ptr %i, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %rc.prev2, ptr undef)
  %e = call ptr @main.exported(ptr %p, ptr null)
  %rc.prev4 = load ptr, ptr %rc.slot3, align 4
  store ptr %e, ptr %rc.slot3, align 4
  call void @runtime.rcRelease(ptr %rc.prev4, ptr undef)
  br i1 %c, label %a, label %b

a:                                                ; preds = %entry
  br label %b

b:                                                ; preds = %a, %entry
  %phi = phi ptr [ %f, %entry ], [ %l, %a ]
  %rc.old = load ptr, ptr %p, align 4
  %rc.same = icmp eq ptr %phi, %rc.old
  %0 = select i1 %rc.same, ptr null, ptr %phi
  call void @runtime.rcRetainAt(ptr %p, ptr %0, ptr undef)
  %1 = select i1 %rc.same, ptr null, ptr %rc.old
  store ptr %phi, ptr %p, align 4
  call void @runtime.rcReleaseAt(ptr %p, ptr %1, ptr undef)
  %g = call ptr @main.checked(ptr %p, ptr null)
  %rc.old5 = load ptr, ptr %p, align 4
  %rc.same6 = icmp eq ptr %g, %rc.old5
  %2 = select i1 %rc.same6, ptr null, ptr %g
  call void @runtime.rcRetainAt(ptr %p, ptr %2, ptr undef)
  %3 = select i1 %rc.same6, ptr null, ptr %rc.old5
  store ptr %g, ptr %p, align 4
  call void @runtime.rcReleaseAt(ptr %p, ptr %3, ptr undef)
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  %rc.held7 = load ptr, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %rc.held7, ptr undef)
  %rc.held8 = load ptr, ptr %rc.slot3, align 4
  call void @runtime.rcRelease(ptr %rc.held8, ptr undef)
  ret void
}

define void @main.window(ptr %p, ptr %q, ptr %context) {
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %rc.slot1 = alloca ptr, align 4
  store ptr null, ptr %rc.slot1, align 4
  %rc.slot4 = alloca ptr, align 4
  store ptr null, ptr %rc.slot4, align 4
  %a = load ptr, ptr %p, align 4
  %av = load i32, ptr %a, align 4
  %b = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %b, %rc.prev
  %1 = select i1 %rc.same, ptr null, ptr %b
  call void @runtime.rcRetain(ptr %1, ptr undef)
  %2 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %b, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %2, ptr undef)
  call void @external(ptr null)
  %bv = load i32, ptr %b, align 4
  %g = call ptr @main.get(ptr %p, ptr null)
  %rc.prev2 = load ptr, ptr %rc.slot1, align 4
  %rc.same3 = icmp eq ptr %g, %rc.prev2
  %3 = select i1 %rc.same3, ptr null, ptr %g
  call void @runtime.rcRetain(ptr %3, ptr undef)
  %4 = select i1 %rc.same3, ptr null, ptr %rc.prev2
  store ptr %g, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %4, ptr undef)
  %rc.old = load ptr, ptr %q, align 4
  store ptr null, ptr %q, align 4
  call void @runtime.rcReleaseAt(ptr %q, ptr %rc.old, ptr undef)
  %gv = load i32, ptr %g, align 4
  %d = call ptr @main.get(ptr %p, ptr null)
  %rc.prev5 = load ptr, ptr %rc.slot4, align 4
  %rc.same6 = icmp eq ptr %d, %rc.prev5
  %5 = select i1 %rc.same6, ptr null, ptr %d
  call void @runtime.rcRetain(ptr %5, ptr undef)
  %6 = select i1 %rc.same6, ptr null, ptr %rc.prev5
  store ptr %d, ptr %rc.slot4, align 4
  call void @runtime.rcRelease(ptr %6, ptr undef)
  call void @external(ptr %d)
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  %rc.held7 = load ptr, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %rc.held7, ptr undef)
  %rc.held8 = load ptr, ptr %rc.slot4, align 4
  call void @runtime.rcRelease(ptr %rc.held8, ptr undef)
  ret void
}

define void @main.walk(ptr %n, ptr %context) {
entry:
  br label %loop

loop:                                             ; preds = %body, %entry
  %cur = phi ptr [ %n, %entry ], [ %next, %body ]
  %done = icmp eq ptr %cur, null
  br i1 %done, label %exit, label %body

body:                                             ; preds = %loop
  %next = load ptr, ptr %cur, align 4
  br label %loop

exit:                                             ; preds = %loop
  call void @external(ptr null)
  ret void
}

define void @main.walkFreeing(ptr %n, ptr %context) {
entry:
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %rc.slot1 = alloca ptr, align 4
  store ptr null, ptr %rc.slot1, align 4
  br label %loop

loop:                                             ; preds = %body, %entry
  %cur = phi ptr [ %n, %entry ], [ %next, %body ]
  %other = phi ptr [ %n, %entry ], [ %cur, %body ]
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %cur, %rc.prev
  %0 = select i1 %rc.same, ptr null, ptr %cur
  call void @runtime.rcRetain(ptr %0, ptr undef)
  %1 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %cur, ptr %rc.slot, align 4
  %rc.prev2 = load ptr, ptr %rc.slot1, align 4
  %rc.same3 = icmp eq ptr %other, %rc.prev2
  %2 = select i1 %rc.same3, ptr null, ptr %other
  call void @runtime.rcRetain(ptr %2, ptr undef)
  %3 = select i1 %rc.same3, ptr null, ptr %rc.prev2
  store ptr %other, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %1, ptr undef)
  call void @runtime.rcRelease(ptr %3, ptr undef)
  %done = icmp eq ptr %cur, %other
  br i1 %done, label %exit, label %body

body:                                             ; preds = %loop
  call void @external(ptr null)
  %next = load ptr, ptr %cur, align 4
  br label %loop

exit:                                             ; preds = %loop
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  %rc.held4 = load ptr, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %rc.held4, ptr undef)
  ret void
}

define internal i1 @main.equal(ptr %a, ptr %b, ptr %context) {
  %eq = icmp eq ptr %a, %b
  ret i1 %eq
}

define internal void @main.drop(ptr %a, ptr %context) {
  call void @external(ptr %a)
  ret void
}

define void @main.pointers(ptr %p, ptr %f, ptr %g, ptr %context) {
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %a = load ptr, ptr %p, align 4
  %eq = call i1 %f(ptr %a, ptr %a, ptr null)
  %av = load i32, ptr %a, align 4
  %b = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %b, %rc.prev
  %1 = select i1 %rc.same, ptr null, ptr %b
  call void @runtime.rcRetain(ptr %1, ptr undef)
  %2 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %b, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %2, ptr undef)
  call void %g(ptr null, ptr null)
  %bv = load i32, ptr %b, align 4
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  ret void
}

define void @main.late(ptr %p, ptr %q, ptr %context) {
  %slot = alloca ptr, align 4
  store ptr null, ptr %slot, align 4
  %rc.old = load ptr, ptr %p, align 4
  %rc.same = icmp eq ptr %q, %rc.old
  %1 = select i1 %rc.same, ptr null, ptr %q
  call void @runtime.rcRetainAt(ptr %p, ptr %1, ptr undef)
  %2 = select i1 %rc.same, ptr null, ptr %rc.old
  store ptr %q, ptr %p, align 4
  call void @runtime.rcReleaseAt(ptr %p, ptr %2, ptr undef)
  %rc.old1 = load ptr, ptr %slot, align 4
  %rc.same2 = icmp eq ptr %q, %rc.old1
  %3 = select i1 %rc.same2, ptr null, ptr %q
  call void @runtime.rcRetain(ptr %3, ptr undef)
  %4 = select i1 %rc.same2, ptr null, ptr %rc.old1
  store ptr %q, ptr %slot, align 4
  call void @runtime.rcRelease(ptr %4, ptr undef)
  call void @external(ptr %slot)
  %rc.local = load ptr, ptr %slot, align 4
  call void @runtime.rcRelease(ptr %rc.local, ptr undef)
  ret void
}

define ptr @main.handOver(ptr %p, ptr %context) {
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %l = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %l, %rc.prev
  %1 = select i1 %rc.same, ptr null, ptr %l
  call void @runtime.rcRetain(ptr %1, ptr undef)
  %2 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %l, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %2, ptr undef)
  call void @external(ptr null)
  ret ptr %l
}

define { ptr, ptr, ptr } @main.handOverTwice(ptr %p, ptr %context) {
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %l = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %l, %rc.prev
  %1 = select i1 %rc.same, ptr null, ptr %l
  call void @runtime.rcRetain(ptr %1, ptr undef)
  %2 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %l, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %2, ptr undef)
  call void @external(ptr null)
  %inner = getelementptr inbounds i8, ptr %l, i32 4
  %r0 = insertvalue { ptr, ptr, ptr } zeroinitializer, ptr %l, 0
  %r1 = insertvalue { ptr, ptr, ptr } %r0, ptr %l, 1
  %r2 = insertvalue { ptr, ptr, ptr } %r1, ptr %inner, 2
  %3 = extractvalue { ptr, ptr, ptr } %r2, 1
  call void @runtime.rcRetain(ptr %3, ptr undef)
  %4 = extractvalue { ptr, ptr, ptr } %r2, 2
  call void @runtime.rcRetain(ptr %4, ptr undef)
  ret { ptr, ptr, ptr } %r2
}

define ptr @main.handOverField(ptr %p, ptr %context) {
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  %l = load { ptr, i32 }, ptr %p, align 4
  %1 = extractvalue { ptr, i32 } %l, 0
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %1, %rc.prev
  %2 = select i1 %rc.same, ptr null, ptr %1
  call void @runtime.rcRetain(ptr %2, ptr undef)
  %3 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %1, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %3, ptr undef)
  call void @external(ptr null)
  %f = extractvalue { ptr, i32 } %l, 0
  ret ptr %f
}

attributes #0 = { "tinygo-norc" }
