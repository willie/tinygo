target datalayout = "e-m:e-p:32:32-i64:64-v128:64:128-a:0:32-n32-S64"
target triple = "armv7m-none-eabi"

@"internal/task.rcFrames" = internal global ptr null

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

define void @main.frame(ptr %p, ptr %q, ptr %context) {
  %rc.frame = alloca [5 x ptr], align 4
  %1 = getelementptr inbounds [5 x ptr], ptr %rc.frame, i32 0, i32 3
  store ptr null, ptr %1, align 4
  %slot = alloca ptr, align 4
  store ptr null, ptr %slot, align 4
  %rc.old = load ptr, ptr %slot, align 4
  %rc.same1 = icmp eq ptr %q, %rc.old
  %2 = select i1 %rc.same1, ptr null, ptr %q
  %rc.prev2 = load ptr, ptr @"internal/task.rcFrames", align 4
  %3 = getelementptr inbounds [5 x ptr], ptr %rc.frame, i32 0, i32 0
  store ptr %rc.prev2, ptr %3, align 4
  %4 = getelementptr inbounds [5 x ptr], ptr %rc.frame, i32 0, i32 1
  store ptr null, ptr %4, align 4
  %5 = getelementptr inbounds [5 x ptr], ptr %rc.frame, i32 0, i32 2
  store ptr @"main.frame$rcunwind", ptr %5, align 4
  %6 = getelementptr inbounds [5 x ptr], ptr %rc.frame, i32 0, i32 4
  store ptr %slot, ptr %6, align 4
  store ptr %rc.frame, ptr @"internal/task.rcFrames", align 4
  call void @runtime.rcRetain(ptr %2, ptr undef)
  %7 = select i1 %rc.same1, ptr null, ptr %rc.old
  store ptr %q, ptr %slot, align 4
  call void @runtime.rcRelease(ptr %7, ptr undef)
  %a = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %1, align 4
  %rc.same = icmp eq ptr %a, %rc.prev
  %8 = select i1 %rc.same, ptr null, ptr %a
  call void @runtime.rcRetain(ptr %8, ptr undef)
  %9 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %a, ptr %1, align 4
  call void @runtime.rcRelease(ptr %9, ptr undef)
  call void @external(ptr %slot)
  %av = load i32, ptr %a, align 4
  %rc.prev3 = load ptr, ptr %rc.frame, align 4
  store ptr %rc.prev3, ptr @"internal/task.rcFrames", align 4
  %rc.held = load ptr, ptr %1, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  %rc.local = load ptr, ptr %slot, align 4
  call void @runtime.rcRelease(ptr %rc.local, ptr undef)
  ret void
}

define void @main.leaf(ptr %p, ptr %q, ptr %context) {
  %slot = alloca ptr, align 4
  store ptr null, ptr %slot, align 4
  %rc.old = load ptr, ptr %slot, align 4
  %rc.same = icmp eq ptr %q, %rc.old
  %1 = select i1 %rc.same, ptr null, ptr %q
  call void @runtime.rcRetain(ptr %1, ptr undef)
  %2 = select i1 %rc.same, ptr null, ptr %rc.old
  store ptr %q, ptr %slot, align 4
  call void @runtime.rcRelease(ptr %2, ptr undef)
  %rc.old1 = load ptr, ptr %p, align 4
  store ptr null, ptr %p, align 4
  call void @runtime.rcReleaseAt(ptr %p, ptr %rc.old1, ptr undef)
  %rc.local = load ptr, ptr %slot, align 4
  call void @runtime.rcRelease(ptr %rc.local, ptr undef)
  ret void
}

define internal void @"main.frame$rcunwind"(ptr %0, ptr %1) {
entry:
  %2 = getelementptr inbounds [5 x ptr], ptr %0, i32 0, i32 3
  %rc.held = load ptr, ptr %2, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  %3 = getelementptr inbounds [5 x ptr], ptr %0, i32 0, i32 4
  %rc.var = load ptr, ptr %3, align 4
  %rc.local = load ptr, ptr %rc.var, align 4
  call void @runtime.rcRelease(ptr %rc.local, ptr undef)
  ret void
}

attributes #0 = { "tinygo-norc" }
