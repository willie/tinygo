target datalayout = "e-m:e-p:32:32-i64:64-v128:64:128-a:0:32-n32-S64"
target triple = "armv7m-none-eabi"

@main.fn = global ptr @main.indirect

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
  %rc.slot = alloca ptr, align 4
  store ptr null, ptr %rc.slot, align 4
  br i1 %c, label %a, label %b

a:                                                ; preds = %entry
  %f = getelementptr inbounds i8, ptr %p, i32 4
  call void @runtime.rcRetain(ptr %f, ptr undef)
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  ret ptr %f

b:                                                ; preds = %entry
  %l = load ptr, ptr %p, align 4
  %rc.prev = load ptr, ptr %rc.slot, align 4
  %rc.same = icmp eq ptr %l, %rc.prev
  %0 = select i1 %rc.same, ptr null, ptr %l
  call void @runtime.rcRetain(ptr %0, ptr undef)
  %1 = select i1 %rc.same, ptr null, ptr %rc.prev
  store ptr %l, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %1, ptr undef)
  call void @runtime.rcRetain(ptr %l, ptr undef)
  %rc.held1 = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held1, ptr undef)
  ret ptr %l
}

define internal ptr @main.indirect(ptr %p, ptr %context) {
  call void @runtime.rcRetain(ptr %p, ptr undef)
  ret ptr %p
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
  br i1 %c, label %a, label %b

a:                                                ; preds = %entry
  br label %b

b:                                                ; preds = %a, %entry
  %phi = phi ptr [ %f, %entry ], [ %l, %a ]
  %rc.prev4 = load ptr, ptr %rc.slot3, align 4
  %rc.same = icmp eq ptr %phi, %rc.prev4
  %0 = select i1 %rc.same, ptr null, ptr %phi
  call void @runtime.rcRetain(ptr %0, ptr undef)
  %1 = select i1 %rc.same, ptr null, ptr %rc.prev4
  store ptr %phi, ptr %rc.slot3, align 4
  call void @runtime.rcRelease(ptr %1, ptr undef)
  call void @runtime.rcRetainAt(ptr %p, ptr %phi, ptr undef)
  %rc.old = load ptr, ptr %p, align 4
  store ptr %phi, ptr %p, align 4
  call void @runtime.rcReleaseAt(ptr %p, ptr %rc.old, ptr undef)
  %rc.held = load ptr, ptr %rc.slot, align 4
  call void @runtime.rcRelease(ptr %rc.held, ptr undef)
  %rc.held5 = load ptr, ptr %rc.slot1, align 4
  call void @runtime.rcRelease(ptr %rc.held5, ptr undef)
  %rc.held6 = load ptr, ptr %rc.slot3, align 4
  call void @runtime.rcRelease(ptr %rc.held6, ptr undef)
  ret void
}

attributes #0 = { "tinygo-norc" }
