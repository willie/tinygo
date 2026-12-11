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

; One path returns a loaded pointer, so the result is owned.
define internal ptr @main.loaded(ptr %p, i1 %c, ptr %context) {
entry:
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

; The borrowed result is not held, the owned one is, and so is the phi.
define void @main.caller(ptr %p, i1 %c, ptr %context) {
entry:
  %f = call ptr @main.field(ptr %p, i1 %c, ptr undef)
  %l = call ptr @main.loaded(ptr %p, i1 %c, ptr undef)
  %i = call ptr @main.indirect(ptr %p, ptr undef)
  br i1 %c, label %a, label %b

a:
  br label %b

b:
  %phi = phi ptr [ %f, %entry ], [ %l, %a ]
  store ptr %phi, ptr %p, align 4
  ret void
}

attributes #0 = { "tinygo-norc" }
