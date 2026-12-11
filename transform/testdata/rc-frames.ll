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

@"internal/task.rcFrames" = internal global ptr null

declare void @external(ptr)

; A held load and a stack variable with a pointer go in a record, linked into
; the chain before the first call and unlinked at the return.
define void @main.frame(ptr %p, ptr %q, ptr %context) {
  %slot = alloca ptr, align 4
  store ptr %q, ptr %slot, align 4
  %a = load ptr, ptr %p, align 4
  call void @external(ptr %slot)
  %av = load i32, ptr %a, align 4
  ret void
}

; Without a call nothing can unwind, so there is no record.
define void @main.leaf(ptr %p, ptr %q, ptr %context) {
  %slot = alloca ptr, align 4
  store ptr %q, ptr %slot, align 4
  store ptr null, ptr %p, align 4
  ret void
}

attributes #0 = { "tinygo-norc" }
