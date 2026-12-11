package transform

// This file implements -gc=rc. It inserts calls to the reference counting
// functions of src/runtime/rc.go into every function, before optimization.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tinygo-org/tinygo/internal/llvmutil"
	"tinygo.org/x/go-llvm"
)

// rcFunctions are the runtime functions this pass inserts calls to.
var rcFunctions = []string{"runtime.rcRetain", "runtime.rcRelease", "runtime.rcRetainAt", "runtime.rcReleaseAt", "runtime.rcCopy", "runtime.rcClear", "runtime.rcDrain"}

// rcWrappers are runtime functions that only call llvm.memcpy, llvm.memmove
// or llvm.memset. Calls to them are counted, so their bodies are not.
var rcWrappers = []string{"runtime.memcpy", "runtime.memmove", "runtime.memzero"}

// maxRCLeaves bounds the pointers in one value or stack variable.
const maxRCLeaves = 1024

// A pointerLeaf locates one pointer inside a value of some type.
type pointerLeaf struct {
	path   []int  // struct field and array indices, outermost first
	offset uint64 // offset in bytes from the start of the value
}

type rcPass struct {
	mod         llvm.Module
	ctx         llvm.Context
	builder     llvm.Builder
	targetData  llvm.TargetData
	ptrType     llvm.Type
	uintptrType llvm.Type

	retain, release, copy, clear, drain llvm.Value
	retainAt, releaseAt                 llvm.Value                 // for a word in memory, see heapSlot
	owned                               map[llvm.Value]bool        // allocators, which return an owned reference
	skip                                map[llvm.Value]bool        // functions that are not instrumented
	borrowed                            map[llvm.Value]bool        // functions that return a borrowed pointer
	freeing                             map[llvm.Value]bool        // functions that may free an object, see findFreeing
	pointed                             map[llvm.Type][]llvm.Value // functions a function pointer may call, by type
	frames                              llvm.Value                 // chain of frames a panic releases, see linkFrame

	// Per function.
	fn         llvm.Value
	entryFirst llvm.Value       // original first instruction of the entry block
	slots      []llvm.Value     // hidden stack slots, each holding one pointer
	holds      map[heldLeaf]int // the index in slots of the slot that holds each held pointer
}

// heldLeaf names one pointer of a held value.
type heldLeaf struct {
	value llvm.Value
	path  string
}

// InsertReferenceCounts adds reference counting to every function in the
// module. It must run before any optimization pass.
func InsertReferenceCounts(mod llvm.Module) []error {
	p := &rcPass{
		mod:        mod,
		ctx:        mod.Context(),
		builder:    mod.Context().NewBuilder(),
		targetData: llvm.NewTargetData(mod.DataLayout()),
		retain:     mod.NamedFunction("runtime.rcRetain"),
		release:    mod.NamedFunction("runtime.rcRelease"),
		retainAt:   mod.NamedFunction("runtime.rcRetainAt"),
		releaseAt:  mod.NamedFunction("runtime.rcReleaseAt"),
		copy:       mod.NamedFunction("runtime.rcCopy"),
		clear:      mod.NamedFunction("runtime.rcClear"),
		drain:      mod.NamedFunction("runtime.rcDrain"),
		frames:     mod.NamedGlobal("internal/task.rcFrames"),
		owned:      map[llvm.Value]bool{},
	}
	defer p.builder.Dispose()
	defer p.targetData.Dispose()
	p.ptrType = llvm.PointerType(p.ctx.Int8Type(), 0)
	p.uintptrType = p.ctx.IntType(p.targetData.PointerSize() * 8)
	alloc := mod.NamedFunction("runtime.alloc")
	for _, fn := range []llvm.Value{p.retain, p.release, p.retainAt, p.releaseAt, p.copy, p.clear, p.drain, alloc} {
		if fn.IsNil() || fn.IsDeclaration() {
			return []error{fmt.Errorf("-gc=rc: the runtime does not define the reference counting functions")}
		}
	}
	p.owned[alloc] = true
	p.skip = p.uninstrumented()
	p.borrowed = p.borrowingFunctions()
	p.findFreeing()

	var functions []llvm.Value
	noCapture := llvm.AttributeKindID(llvmutil.NoCaptureAttrName())
	for fn := range llvmutil.Functions(mod) {
		switch {
		case fn.IsDeclaration():
			// A C function may retain a pointer and keep it.
			for i := 1; i <= fn.ParamsCount(); i++ {
				fn.RemoveEnumAttributeAtIndex(i, noCapture)
			}
		case p.freeing[fn] && !p.skip[fn]:
			functions = append(functions, fn)
		}
	}
	var errs []error
	for _, fn := range functions {
		if err := p.function(fn); err != nil {
			errs = append(errs, err)
		}
	}
	for fn := range llvmutil.Functions(mod) {
		if fn.IsDeclaration() || p.skip[fn] {
			continue
		}
		// Counting reads and writes memory that the function did not before,
		// and functions it calls may now free.
		for _, name := range rcStaleAttributes {
			kind := llvm.AttributeKindID(name)
			for i := -1; i <= fn.ParamsCount(); i++ {
				fn.RemoveEnumAttributeAtIndex(i, kind)
			}
		}
	}
	return errs
}

// rcStaleAttributes are attributes inferred before this pass that the calls
// it inserts can make false.
var rcStaleAttributes = []string{
	"memory", "readnone", "readonly", "writeonly", llvmutil.NoCaptureAttrName(), "nofree",
	"nosync", "norecurse", "willreturn", "mustprogress", "speculatable",
}

// uninstrumented returns the memory manager, which the compiler has marked,
// and the wrappers around the memory intrinsics.
func (p *rcPass) uninstrumented() map[llvm.Value]bool {
	skip := map[llvm.Value]bool{}
	for fn := range llvmutil.Functions(p.mod) {
		if !fn.GetStringAttributeAtIndex(-1, "tinygo-norc").IsNil() || slices.Contains(rcWrappers, fn.Name()) {
			skip[fn] = true
		}
	}
	return skip
}

// borrowingFunctions returns the functions whose pointer result always points
// into an object one of their pointer parameters points into, or is nil. Such
// a result needs no reference of its own. The caller holds the argument, or
// got it from a value it holds, until it computes the argument again or
// returns. A result used after that passes through a phi, which is then held,
// because the hold that recomputes the argument counts as a free.
func (p *rcPass) borrowingFunctions() map[llvm.Value]bool {
	borrowed := map[llvm.Value]bool{}
	for fn := range llvmutil.Functions(p.mod) {
		if fn.IsDeclaration() || p.skip[fn] || p.owned[fn] ||
			fn.GlobalValueType().ReturnType().TypeKind() != llvm.PointerTypeKind {
			continue
		}
		// A caller through a function pointer expects an owned result.
		if directOnly(fn) && returnsParamPointer(fn) {
			borrowed[fn] = true
		}
	}
	return borrowed
}

// directOnly reports whether fn is only called directly, from this module.
func directOnly(fn llvm.Value) bool {
	if l := fn.Linkage(); l != llvm.InternalLinkage && l != llvm.PrivateLinkage {
		return false
	}
	for _, use := range getUses(fn) {
		if use.IsACallInst().IsNil() || use.CalledValue() != fn {
			return false
		}
		// A call may also pass fn as an argument.
		for i := range use.OperandsCount() - 1 {
			if use.Operand(i) == fn {
				return false
			}
		}
	}
	return true
}

// findFreeing finds the functions that may free an object. The others store
// no pointer, copy or clear no memory, and call only each other or exits. Every object alive when one of them is called is alive
// when it returns, so they are not instrumented and their results are borrowed.
func (p *rcPass) findFreeing() {
	freeing := map[llvm.Value]bool{}
	p.freeing = freeing
	p.pointed = map[llvm.Type][]llvm.Value{}
	var candidates []llvm.Value
	for fn := range llvmutil.Functions(p.mod) {
		if !directOnly(fn) {
			t := fn.GlobalValueType()
			p.pointed[t] = append(p.pointed[t], fn)
		}
		// A caller through a function pointer expects owned results.
		if fn.IsDeclaration() || p.skip[fn] || p.owned[fn] ||
			typeHasPointers(fn.GlobalValueType().ReturnType()) && !directOnly(fn) {
			freeing[fn] = true
		} else {
			candidates = append(candidates, fn)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, fn := range candidates {
			if freeing[fn] {
				continue
			}
		blocks:
			for bb := range llvmutil.BasicBlocks(fn) {
				for inst := range llvmutil.Instructions(bb) {
					if p.mayFree(inst) && !exits(inst) {
						freeing[fn] = true
						changed = true
						break blocks
					}
				}
			}
		}
	}
}

// exits reports whether inst is a call that does not return and is passed no
// pointer the caller holds. What it frees is not used again.
func exits(inst llvm.Value) bool {
	if inst.IsACallInst().IsNil() || llvm.NextInstruction(inst).IsAUnreachableInst().IsNil() {
		return false
	}
	for i := range inst.OperandsCount() - 1 {
		if arg := inst.Operand(i); typeHasPointers(arg.Type()) && arg.IsAConstant().IsNil() {
			return false
		}
	}
	return true
}

// mayFree reports whether inst may free an object.
func (p *rcPass) mayFree(inst llvm.Value) bool {
	switch {
	case !inst.IsAStoreInst().IsNil():
		return typeHasPointers(inst.Operand(0).Type())
	case inst.InstructionOpcode() == llvm.AtomicRMW, inst.InstructionOpcode() == llvm.AtomicCmpXchg:
		return inst.Operand(1).Type().TypeKind() == llvm.PointerTypeKind
	case !inst.IsAInvokeInst().IsNil():
		return true
	case !inst.IsACallInst().IsNil():
		fn := inst.CalledValue().IsAFunction()
		if fn.IsNil() {
			if !inst.CalledValue().IsAInlineAsm().IsNil() {
				return true
			}
			// A call through a function pointer of another type is undefined in LLVM.
			targets := p.pointed[inst.CalledFunctionType()]
			return len(targets) == 0 || slices.ContainsFunc(targets, func(fn llvm.Value) bool { return p.freeing[fn] })
		}
		if name := fn.Name(); strings.HasPrefix(name, "llvm.") {
			return strings.HasPrefix(name, "llvm.memcpy.") || strings.HasPrefix(name, "llvm.memmove.") || strings.HasPrefix(name, "llvm.memset.")
		}
		return p.freeing[fn]
	}
	return false
}

// returnsParamPointer reports whether every return of fn returns nil or a
// getelementptr or cast chain on one of its parameters.
func returnsParamPointer(fn llvm.Value) bool {
	for bb := range llvmutil.BasicBlocks(fn) {
		ret := bb.LastInstruction()
		if ret.IsAReturnInst().IsNil() {
			continue
		}
		v := ret.Operand(0)
		for {
			if !v.IsAGetElementPtrInst().IsNil() || !v.IsABitCastInst().IsNil() {
				v = v.Operand(0)
				continue
			}
			break
		}
		if v.IsNull() {
			continue
		}
		if v.IsAArgument().IsNil() || v.Type().TypeKind() != llvm.PointerTypeKind {
			return false
		}
	}
	return true
}

// function instruments one function.
func (p *rcPass) function(fn llvm.Value) error {
	p.fn = fn
	p.slots = nil
	p.holds = map[heldLeaf]int{}

	// Inlined counting calls split the entry block. An alloca left after one
	// becomes dynamic, so fixed-size allocas move to the start first.
	entry := fn.EntryBasicBlock()
	var anchor llvm.Value
	for _, inst := range slices.Collect(llvmutil.Instructions(entry)) {
		isFixed := !inst.IsAAllocaInst().IsNil() && inst.Operand(0).IsConstant()
		switch {
		case anchor.IsNil() && !isFixed:
			anchor = inst
		case !anchor.IsNil() && isFixed:
			p.builder.SetInsertPointBefore(anchor)
			name := inst.Name()
			inst.RemoveFromParentAsInstruction()
			p.builder.InsertWithName(inst, name)
		}
	}
	p.entryFirst = entry.FirstInstruction()

	// Collect the instructions first so that inserted ones are not instrumented.
	mayUnwind := false
	var allocas, loads, stores, calls, copies, clears, phis, rets, swaps, lifetimes []llvm.Value
	for bb := range llvmutil.BasicBlocks(fn) {
		for inst := range llvmutil.Instructions(bb) {
			for i := range inst.OperandsCount() {
				if op := inst.Operand(i); !op.IsNil() && op.IsConstant() {
					if d := defined(op); d != op {
						inst.SetOperand(i, d)
					}
				}
			}
			switch {
			case !inst.IsAAllocaInst().IsNil():
				allocas = append(allocas, inst)
			case !inst.IsALoadInst().IsNil():
				if typeHasPointers(inst.Type()) {
					loads = append(loads, inst)
				}
			case !inst.IsAStoreInst().IsNil():
				if typeHasPointers(inst.Operand(0).Type()) {
					stores = append(stores, inst)
				}
			case !inst.IsAPHINode().IsNil():
				if typeHasPointers(inst.Type()) {
					phis = append(phis, inst)
				}
			case !inst.IsAReturnInst().IsNil():
				rets = append(rets, inst)
			case !inst.IsAInvokeInst().IsNil():
				return errorAt(inst, "-gc=rc: invoke instructions are not supported")
			case inst.InstructionOpcode() == llvm.AtomicRMW, inst.InstructionOpcode() == llvm.AtomicCmpXchg:
				if inst.Operand(1).Type().TypeKind() == llvm.PointerTypeKind {
					swaps = append(swaps, inst)
				}
			case !inst.IsACallInst().IsNil():
				if !inst.CalledValue().IsAInlineAsm().IsNil() {
					continue
				}
				name := inst.CalledValue().Name()
				if !strings.HasPrefix(name, "llvm.") {
					mayUnwind = true // a panic is a call
				}
				switch {
				case strings.HasPrefix(name, "llvm.lifetime."):
					lifetimes = append(lifetimes, inst)
				case strings.HasPrefix(name, "llvm.memcpy."), strings.HasPrefix(name, "llvm.memmove."),
					name == rcWrappers[0], name == rcWrappers[1]:
					copies = append(copies, inst)
				case strings.HasPrefix(name, "llvm.memset."), name == rcWrappers[2]:
					clears = append(clears, inst)
				case strings.HasPrefix(name, "llvm."):
					// Other intrinsics do not produce heap pointers.
				case p.borrowed[inst.CalledValue()]:
					// See borrowingFunctions.
				case !p.mayFree(inst) && typeHasPointers(inst.Type()):
					// See findFreeing. The result is treated like a loaded pointer.
					loads = append(loads, inst)
				case inst.Type().TypeKind() != llvm.VoidTypeKind && typeHasPointers(inst.Type()):
					calls = append(calls, inst)
				}
			}
		}
	}

	// Stack variables start out zeroed, so the first store into one releases
	// nothing. They stay live outside their lifetime markers, so those go.
	for _, inst := range lifetimes {
		inst.EraseFromParentAsInstruction()
	}
	var stackVars []stackVar
	for _, alloca := range allocas {
		p.before(llvm.NextInstruction(alloca))
		p.builder.CreateStore(llvm.ConstNull(alloca.AllocatedType()), alloca)
		leaves, err := p.leaves(alloca, alloca.AllocatedType())
		if err != nil {
			return err
		}
		if len(leaves) == 0 {
			continue
		}
		// A pointer word that also receives other data is not counted.
		raw, ok := p.rawData(alloca)
		if !ok {
			continue
		}
		leaves = slices.DeleteFunc(leaves, func(leaf pointerLeaf) bool {
			return slices.ContainsFunc(raw, func(r [2]uint64) bool {
				return r[0] < leaf.offset+uint64(p.targetData.PointerSize()) && leaf.offset < r[1]
			})
		})
		if len(leaves) == 0 {
			continue
		}
		if alloca.InstructionParent() != fn.EntryBasicBlock() {
			return errorAt(alloca, "-gc=rc: stack variable with pointers outside the entry block")
		}
		stackVars = append(stackVars, stackVar{alloca, leaves})
	}

	held := p.needHold(loads, phis)
	loads = slices.DeleteFunc(loads, func(v llvm.Value) bool { return !held[v] })
	phis = slices.DeleteFunc(phis, func(v llvm.Value) bool { return !held[v] })
	for _, inst := range loads {
		if err := p.hold([]llvm.Value{inst}, llvm.NextInstruction(inst), false); err != nil {
			return err
		}
	}
	for _, inst := range calls {
		if err := p.hold([]llvm.Value{inst}, llvm.NextInstruction(inst), p.returnsOwned(inst.CalledValue())); err != nil {
			return err
		}
	}
	// The phi nodes of a block change at once, so they are held as a group.
	for len(phis) != 0 {
		n := 1
		for n < len(phis) && phis[n].InstructionParent() == phis[0].InstructionParent() {
			n++
		}
		next := llvm.NextInstruction(phis[n-1])
		for !next.IsAPHINode().IsNil() {
			next = llvm.NextInstruction(next)
		}
		if err := p.hold(phis[:n], next, false); err != nil {
			return err
		}
		phis = phis[n:]
	}

	for _, inst := range stores {
		value, dst := inst.Operand(0), inst.Operand(1)
		leaves, err := p.leaves(inst, value.Type())
		if err != nil {
			return err
		}
		p.before(inst)
		addrs := make([]llvm.Value, len(leaves))
		olds := make([]llvm.Value, len(leaves))
		null := llvm.ConstNull(p.ptrType)
		for i, leaf := range leaves {
			addrs[i] = p.address(dst, leaf)
			ptr := p.extract(value, leaf)
			olds[i] = p.builder.CreateLoad(p.ptrType, addrs[i], "rc.old")
			if !ptr.IsAConstant().IsNil() {
				continue // a constant is not counted
			}
			// Storing the pointer already there changes no count.
			same := p.builder.CreateICmp(llvm.IntEQ, ptr, olds[i], "rc.same")
			p.retainIn(dst, addrs[i], p.builder.CreateSelect(same, null, ptr, ""))
			olds[i] = p.builder.CreateSelect(same, null, olds[i], "")
		}
		p.before(llvm.NextInstruction(inst))
		for i, old := range olds {
			p.releaseIn(dst, addrs[i], old)
		}
	}

	for _, inst := range swaps {
		// The address is the first operand and the new value the last.
		dst, newValue := inst.Operand(0), inst.Operand(inst.OperandsCount()-1)
		p.before(inst)
		p.retainIn(dst, dst, newValue)
		next := llvm.NextInstruction(inst)
		if inst.InstructionOpcode() == llvm.AtomicRMW {
			// Memory may not have counted the old value, so the result is
			// retained before memory gives up its reference.
			if err := p.hold([]llvm.Value{inst}, next, false); err != nil {
				return err
			}
			p.releaseIn(dst, dst, inst)
			continue
		}
		// A compare-and-swap that fails did not store the new value.
		p.before(next)
		old := p.builder.CreateExtractValue(inst, 0, "rc.old")
		swapped := p.builder.CreateExtractValue(inst, 1, "rc.swapped")
		p.releaseIn(dst, dst, p.builder.CreateSelect(swapped, old, newValue, "rc.dropped"))
	}

	for _, inst := range copies {
		p.before(inst)
		p.call(p.copy, inst.Operand(0), inst.Operand(1), p.size(inst.Operand(2)))
		// What the copy overwrote is freed once the copy is done.
		p.before(llvm.NextInstruction(inst))
		p.call(p.drain)
	}
	for _, inst := range clears {
		// The size is the last argument before the flags or the context.
		size := inst.Operand(1)
		if strings.HasPrefix(inst.CalledValue().Name(), "llvm.memset.") {
			size = inst.Operand(2)
		}
		p.before(inst)
		p.call(p.clear, inst.Operand(0), p.size(size))
		// What the clear overwrote is freed once the clear is done.
		p.before(llvm.NextInstruction(inst))
		p.call(p.drain)
	}

	var frame llvm.Value
	if !p.frames.IsNil() && mayUnwind && (len(p.slots) != 0 || len(stackVars) != 0) {
		var err error
		if frame, err = p.linkFrame(stackVars); err != nil {
			return err
		}
	}

	for _, ret := range rets {
		p.before(ret)
		if !frame.IsNil() {
			// Unlinked first, so a release that panics leaks the rest.
			p.builder.CreateStore(p.builder.CreateLoad(p.ptrType, frame, "rc.prev"), p.frames)
		}
		// A returned pointer that a slot holds takes the slot's reference.
		given := map[int]bool{}
		if ret.OperandsCount() != 0 && !p.borrowed[fn] {
			value := ret.Operand(0)
			leaves, err := p.leaves(ret, value.Type())
			if err != nil {
				return err
			}
			for _, leaf := range leaves {
				if i, ok := p.holds[source(value, leaf.path)]; ok && !given[i] {
					given[i] = true
					continue
				}
				p.call(p.retain, p.extract(value, leaf))
			}
		}
		for i, slot := range p.slots {
			if !given[i] {
				p.call(p.release, p.builder.CreateLoad(p.ptrType, slot, "rc.held"))
			}
		}
		for _, v := range stackVars {
			for _, leaf := range v.leaves {
				p.call(p.release, p.builder.CreateLoad(p.ptrType, p.address(v.alloca, leaf), "rc.local"))
			}
		}
	}
	return nil
}

// source finds the value and the path in it that the pointer at path in value
// was taken from, through insertvalue, extractvalue and bitcast.
func source(value llvm.Value, path []int) heldLeaf {
	for {
		switch {
		case !value.IsAInsertValueInst().IsNil():
			idx := value.Indices()
			n := min(len(idx), len(path))
			if !slices.Equal(toInts(idx[:n]), path[:n]) {
				value = value.Operand(0)
				continue
			}
			if len(idx) > len(path) {
				return heldLeaf{value, fmt.Sprint(path)}
			}
			value, path = value.Operand(1), path[len(idx):]
		case !value.IsAExtractValueInst().IsNil():
			value, path = value.Operand(0), append(toInts(value.Indices()), path...)
		case !value.IsABitCastInst().IsNil():
			value = value.Operand(0)
		default:
			return heldLeaf{value, fmt.Sprint(path)}
		}
	}
}

func toInts(idx []uint32) []int {
	ints := make([]int, len(idx))
	for i, x := range idx {
		ints[i] = int(x)
	}
	return ints
}

// stackVar is a stack variable with pointers that are counted.
type stackVar struct {
	alloca llvm.Value
	leaves []pointerLeaf
}

// linkFrame links a record of what the function holds into its goroutine's
// chain: prev, a func value that releases, hold slots, stack variable addresses.
func (p *rcPass) linkFrame(vars []stackVar) (llvm.Value, error) {
	entry := p.fn.EntryBasicBlock()
	recType := llvm.ArrayType(p.ptrType, 3+len(p.slots)+len(vars))
	p.before(entry.FirstInstruction())
	frame := p.builder.CreateAlloca(recType, "rc.frame")
	field := func(rec llvm.Value, i int) llvm.Value {
		zero := llvm.ConstInt(p.ctx.Int32Type(), 0, false)
		index := llvm.ConstInt(p.ctx.Int32Type(), uint64(i), false)
		return p.builder.CreateInBoundsGEP(recType, rec, []llvm.Value{zero, index}, "")
	}
	geps := make([]llvm.Value, len(p.slots))
	for i := range p.slots {
		geps[i] = field(frame, 3+i)
	}
	// The builder is before the first slot, so slots go after the last use.
	for i, slot := range p.slots {
		slot.ReplaceAllUsesWith(geps[i])
		slot.EraseFromParentAsInstruction()
	}
	p.slots = geps

	unwindType := llvm.FunctionType(p.ctx.VoidType(), []llvm.Type{p.ptrType, p.ptrType}, false)
	unwind := llvm.AddFunction(p.mod, p.fn.Name()+"$rcunwind", unwindType)
	unwind.SetLinkage(llvm.InternalLinkage)
	p.builder.SetInsertPointAtEnd(p.ctx.AddBasicBlock(unwind, "entry"))
	p.builder.SetCurrentDebugLocation(0, 0, llvm.Metadata{}, llvm.Metadata{})
	rec := unwind.Param(0)
	for i := range p.slots {
		p.call(p.release, p.builder.CreateLoad(p.ptrType, field(rec, 3+i), "rc.held"))
	}
	for j, v := range vars {
		addr := p.builder.CreateLoad(p.ptrType, field(rec, 3+len(p.slots)+j), "rc.var")
		for _, leaf := range v.leaves {
			p.call(p.release, p.builder.CreateLoad(p.ptrType, p.address(addr, leaf), "rc.local"))
		}
	}
	p.builder.CreateRetVoid()

	// Only a call can unwind, so the record is linked before the first one.
	earlier := map[llvm.Value]bool{}
	link := entry.FirstInstruction()
	for link.IsACallInst().IsNil() && !llvm.NextInstruction(link).IsNil() {
		earlier[link] = true
		link = llvm.NextInstruction(link)
	}
	for _, v := range vars {
		if !earlier[v.alloca] {
			return llvm.Value{}, errorAt(v.alloca, "-gc=rc: stack variable with pointers after a call")
		}
	}
	p.before(link)
	p.builder.CreateStore(p.builder.CreateLoad(p.ptrType, p.frames, "rc.prev"), field(frame, 0))
	p.builder.CreateStore(llvm.ConstNull(p.ptrType), field(frame, 1))
	p.builder.CreateStore(unwind, field(frame, 2))
	for j, v := range vars {
		p.builder.CreateStore(v.alloca, field(frame, 3+len(p.slots)+j))
	}
	p.builder.CreateStore(frame, p.frames)
	return frame, nil
}

// needHold returns the loads and phis that must hold a reference. One needs
// none if nothing between it and the uses of its pointers can free an object.
// A held value releases its previous value, so it counts as a free.
func (p *rcPass) needHold(loads, phis []llvm.Value) map[llvm.Value]bool {
	held := map[llvm.Value]bool{}
	candidates := append(slices.Clone(loads), phis...)
	preds := map[llvm.BasicBlock][]llvm.BasicBlock{}
	for bb := range llvmutil.BasicBlocks(p.fn) {
		term := bb.LastInstruction()
		for i := range term.SuccessorsCount() {
			preds[term.Successor(i)] = append(preds[term.Successor(i)], bb)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, v := range candidates {
			if !held[v] && !p.clean(v, held, preds) {
				held[v] = true
				changed = true
			}
		}
	}
	return held
}

// clean reports whether no instruction on a path from def to a use of its
// pointers may free an object.
func (p *rcPass) clean(def llvm.Value, held map[llvm.Value]bool, preds map[llvm.BasicBlock][]llvm.BasicBlock) bool {
	frees := func(inst llvm.Value) bool { return held[inst] || p.mayFree(inst) }
	defBlock := def.InstructionParent()
	if !def.IsAPHINode().IsNil() {
		// Held phis of the block are held after all of them.
		for inst := defBlock.FirstInstruction(); !inst.IsAPHINode().IsNil(); inst = llvm.NextInstruction(inst) {
			if held[inst] {
				return false
			}
		}
	}
	// An end is an instruction that uses the pointers, or the end of a block
	// that passes them to a phi.
	type end struct {
		inst      llvm.Value
		inclusive bool
	}
	var ends []end
	values := []llvm.Value{def}
	seen := map[llvm.Value]bool{def: true}
	for len(values) != 0 {
		v := values[len(values)-1]
		values = values[:len(values)-1]
		for _, use := range getUses(v) {
			switch {
			case !use.IsAPHINode().IsNil():
				for i := range use.IncomingCount() {
					if use.IncomingValue(i) == v {
						ends = append(ends, end{use.IncomingBlock(i).LastInstruction(), true})
					}
				}
			case !use.IsAGetElementPtrInst().IsNil(), !use.IsABitCastInst().IsNil(),
				!use.IsASelectInst().IsNil(), !use.IsAExtractValueInst().IsNil(), !use.IsAInsertValueInst().IsNil():
				if typeHasPointers(use.Type()) && !seen[use] {
					seen[use] = true
					values = append(values, use)
				}
			case !use.IsALoadInst().IsNil(), !use.IsAStoreInst().IsNil(), !use.IsAICmpInst().IsNil(), !use.IsAReturnInst().IsNil():
				// A store or return retains what it stores before releasing anything.
				ends = append(ends, end{use, false})
			case !use.IsACallInst().IsNil():
				if p.mayFree(use) {
					return false
				}
				if p.borrowed[use.CalledValue()] && !seen[use] {
					seen[use] = true
					values = append(values, use)
				}
				ends = append(ends, end{use, false})
			default:
				return false
			}
		}
	}
	// Walk back from each end to def.
	visited := map[llvm.BasicBlock]bool{}
	for len(ends) != 0 {
		e := ends[len(ends)-1]
		ends = ends[:len(ends)-1]
		inst := e.inst
		if !e.inclusive {
			inst = llvm.PrevInstruction(inst)
		}
		for ; !inst.IsNil() && inst != def; inst = llvm.PrevInstruction(inst) {
			if frees(inst) {
				return false
			}
		}
		if inst == def {
			continue
		}
		for _, pred := range preds[e.inst.InstructionParent()] {
			if !visited[pred] {
				visited[pred] = true
				ends = append(ends, end{pred.LastInstruction(), true})
			}
		}
	}
	return true
}

// defined returns the constant c with its undefined pointers replaced by nil,
// because an undefined pointer may turn into any value and would be counted.
func defined(c llvm.Value) llvm.Value {
	t := c.Type()
	if !typeHasPointers(t) {
		return c
	}
	if c.IsUndef() {
		return llvm.ConstNull(t)
	}
	if c.IsAConstantStruct().IsNil() && c.IsAConstantArray().IsNil() {
		return c
	}
	fields := make([]llvm.Value, c.OperandsCount())
	changed := false
	for i := range fields {
		fields[i] = defined(c.Operand(i))
		changed = changed || fields[i] != c.Operand(i)
	}
	if !changed {
		return c
	}
	if t.TypeKind() == llvm.ArrayTypeKind {
		return llvm.ConstArray(t.ElementType(), fields)
	}
	return llvm.ConstNamedStruct(t, fields)
}

// rawData returns the byte ranges of the memory at ptr that a value without
// pointers is stored into. It reports false if it cannot tell.
func (p *rcPass) rawData(ptr llvm.Value) ([][2]uint64, bool) {
	var raw [][2]uint64
	for _, use := range getUses(ptr) {
		switch {
		case !use.IsAStoreInst().IsNil():
			if t := use.Operand(0).Type(); use.Operand(1) == ptr && !typeHasPointers(t) {
				raw = append(raw, [2]uint64{0, p.targetData.TypeStoreSize(t)})
			}
		case !use.IsAGetElementPtrInst().IsNil():
			inner, ok := p.rawData(use)
			if ok {
				inner, ok = p.gepRanges(use, inner)
			}
			if !ok {
				return nil, false
			}
			raw = append(raw, inner...)
		}
	}
	return raw, true
}

// gepRanges moves byte ranges from the result of a getelementptr to its base
// pointer. A variable array index may select any element, so the ranges are
// repeated in each. It reports false for an index it cannot bound.
func (p *rcPass) gepRanges(gep llvm.Value, ranges [][2]uint64) ([][2]uint64, bool) {
	t := gep.GEPSourceElementType()
	shift := func(offset uint64) {
		for i := range ranges {
			ranges[i][0] += offset
			ranges[i][1] += offset
		}
	}
	for i := 1; i < gep.OperandsCount(); i++ {
		index := gep.Operand(i)
		constant := !index.IsAConstantInt().IsNil() && index.SExtValue() >= 0
		switch {
		case i == 1:
			if !constant {
				return nil, false
			}
			shift(index.ZExtValue() * p.targetData.TypeAllocSize(t))
		case t.TypeKind() == llvm.StructTypeKind:
			n := int(index.ZExtValue())
			shift(p.targetData.ElementOffset(t, n))
			t = t.StructElementTypes()[n]
		case t.TypeKind() == llvm.ArrayTypeKind:
			length := t.ArrayLength()
			t = t.ElementType()
			size := p.targetData.TypeAllocSize(t)
			switch {
			case constant:
				shift(index.ZExtValue() * size)
			case !typeHasPointers(t):
				// The ranges stay inside an element that has no pointer words.
				ranges = nil
			default:
				element := ranges
				ranges = nil
				for k := range uint64(length) {
					for _, r := range element {
						ranges = append(ranges, [2]uint64{r[0] + k*size, r[1] + k*size})
					}
				}
			}
		default:
			return nil, false
		}
	}
	return ranges, true
}

// returnsOwned reports whether a call to callee returns references that the
// caller must release. Anything else returns a pointer it has not retained.
func (p *rcPass) returnsOwned(callee llvm.Value) bool {
	fn := callee.IsAFunction()
	switch {
	case fn.IsNil():
		return true // function pointer, assumed to be a Go function
	case p.owned[fn]:
		return true
	case p.skip[fn]:
		return false
	case fn.IsDeclaration():
		// An interface method call is a declaration until interface lowering.
		stub := llvmutil.ReadInterfaceStub(fn)
		return stub != nil && stub.Invoke != ""
	}
	return true
}

// hold keeps the pointers in values alive until the values are computed again
// or the function returns. If owned is false, the pointers are retained first.
func (p *rcPass) hold(values []llvm.Value, next llvm.Value, owned bool) error {
	type held struct {
		value llvm.Value
		leaf  pointerLeaf
		slot  llvm.Value
	}
	var all []held
	for _, value := range values {
		leaves, err := p.leaves(value, value.Type())
		if err != nil {
			return err
		}
		for _, leaf := range leaves {
			p.holds[heldLeaf{value, fmt.Sprint(leaf.path)}] = len(p.slots)
			all = append(all, held{value, leaf, p.newSlot()})
		}
	}
	// Retain everything before releasing anything. An earlier pointer of one
	// value may be the new pointer of another.
	p.before(next)
	olds := make([]llvm.Value, len(all))
	null := llvm.ConstNull(p.ptrType)
	for i, h := range all {
		ptr := p.extract(h.value, h.leaf)
		olds[i] = p.builder.CreateLoad(p.ptrType, h.slot, "rc.prev")
		if !owned {
			// A value held again, as in a loop, needs no new reference.
			same := p.builder.CreateICmp(llvm.IntEQ, ptr, olds[i], "rc.same")
			p.call(p.retain, p.builder.CreateSelect(same, null, ptr, ""))
			olds[i] = p.builder.CreateSelect(same, null, olds[i], "")
		}
		p.builder.CreateStore(ptr, h.slot)
	}
	for _, old := range olds {
		p.call(p.release, old)
	}
	return nil
}

// newSlot creates a hidden stack slot holding a nil pointer.
func (p *rcPass) newSlot() llvm.Value {
	p.before(p.entryFirst)
	slot := p.builder.CreateAlloca(p.ptrType, "rc.slot")
	p.builder.CreateStore(llvm.ConstNull(p.ptrType), slot)
	p.slots = append(p.slots, slot)
	return slot
}

// before positions the builder before inst. A call that can be inlined needs
// a debug location in a function that has debug information.
func (p *rcPass) before(inst llvm.Value) {
	p.builder.SetInsertPointBefore(inst)
	if sp := p.fn.Subprogram(); sp.C != nil && inst.InstructionDebugLoc().C == nil {
		p.builder.SetCurrentDebugLocation(0, 0, sp, llvm.Metadata{})
	}
}

// heapSlot reports whether ptr may point into a heap object. A pointer word
// in a heap object that points into the same object is not a reference.
func heapSlot(ptr llvm.Value) bool {
	for {
		switch {
		case !ptr.IsAAllocaInst().IsNil(), !ptr.IsAGlobalValue().IsNil():
			return false
		case !ptr.IsAGetElementPtrInst().IsNil():
			ptr = ptr.Operand(0)
		case !ptr.IsAConstantExpr().IsNil() && ptr.Opcode() == llvm.GetElementPtr:
			ptr = ptr.Operand(0)
		default:
			return true
		}
	}
}

// retainIn retains value, which is stored at addr in the memory dst points into.
func (p *rcPass) retainIn(dst, addr, value llvm.Value) {
	if heapSlot(dst) {
		p.call(p.retainAt, addr, value)
	} else {
		p.call(p.retain, value)
	}
}

// releaseIn releases value, which was stored at addr in the memory dst points into.
func (p *rcPass) releaseIn(dst, addr, value llvm.Value) {
	if heapSlot(dst) {
		p.call(p.releaseAt, addr, value)
	} else {
		p.call(p.release, value)
	}
}

// call calls a runtime function at the builder's position. Runtime functions
// take a trailing context parameter, which is unused.
func (p *rcPass) call(fn llvm.Value, args ...llvm.Value) {
	if (fn == p.retain || fn == p.release) && !args[0].IsAConstant().IsNil() {
		return // constants never point into the heap
	}
	if (fn == p.retainAt || fn == p.releaseAt) && !args[1].IsAConstant().IsNil() {
		return
	}
	args = append(args, llvm.Undef(p.ptrType))
	p.builder.CreateCall(fn.GlobalValueType(), fn, args, "")
}

// size converts the size argument of a memory intrinsic to a uintptr.
func (p *rcPass) size(size llvm.Value) llvm.Value {
	switch width := size.Type().IntTypeWidth(); {
	case width < p.uintptrType.IntTypeWidth():
		return p.builder.CreateZExt(size, p.uintptrType, "")
	case width > p.uintptrType.IntTypeWidth():
		return p.builder.CreateTrunc(size, p.uintptrType, "")
	}
	return size
}

// extract returns the pointer at leaf in value.
func (p *rcPass) extract(value llvm.Value, leaf pointerLeaf) llvm.Value {
	for _, index := range leaf.path {
		value = p.builder.CreateExtractValue(value, index, "")
	}
	return value
}

// address returns the address of the pointer at leaf in the value at ptr.
func (p *rcPass) address(ptr llvm.Value, leaf pointerLeaf) llvm.Value {
	if leaf.offset == 0 {
		return ptr
	}
	offset := llvm.ConstInt(p.uintptrType, leaf.offset, false)
	return p.builder.CreateInBoundsGEP(p.ctx.Int8Type(), ptr, []llvm.Value{offset}, "")
}

// leaves returns the location of every pointer in a value of type t. The
// instruction is only used to report an error.
func (p *rcPass) leaves(inst llvm.Value, t llvm.Type) ([]pointerLeaf, error) {
	var leaves []pointerLeaf
	var walk func(t llvm.Type, path []int, offset uint64) error
	walk = func(t llvm.Type, path []int, offset uint64) error {
		switch t.TypeKind() {
		case llvm.PointerTypeKind:
			if len(leaves) == maxRCLeaves {
				return errorAt(inst, fmt.Sprintf("-gc=rc: value with more than %d pointers", maxRCLeaves))
			}
			leaves = append(leaves, pointerLeaf{append([]int(nil), path...), offset})
		case llvm.StructTypeKind:
			for i, elem := range t.StructElementTypes() {
				if err := walk(elem, append(path, i), offset+p.targetData.ElementOffset(t, i)); err != nil {
					return err
				}
			}
		case llvm.ArrayTypeKind:
			elem := t.ElementType()
			if !typeHasPointers(elem) {
				return nil
			}
			size := p.targetData.TypeAllocSize(elem)
			for i := 0; i < t.ArrayLength(); i++ {
				if err := walk(elem, append(path, i), offset+uint64(i)*size); err != nil {
					return err
				}
			}
		case llvm.VectorTypeKind:
			if typeHasPointers(t) {
				return errorAt(inst, "-gc=rc: vector of pointers")
			}
		}
		return nil
	}
	err := walk(t, nil, 0)
	return leaves, err
}

// rcPairFunctions stay calls until OptimizeReferenceCounts has run. The
// runtime does not mark them noinline itself.
var rcPairFunctions = []string{"runtime.rcRetain", "runtime.rcRelease"}

// keepCalls marks the named functions noinline.
func keepCalls(mod llvm.Module, names []string) {
	kind := llvm.AttributeKindID("noinline")
	for _, name := range names {
		if fn := mod.NamedFunction(name); !fn.IsNil() {
			fn.AddFunctionAttr(mod.Context().CreateEnumAttribute(kind, 0))
		}
	}
}

// releaseCalls lets the named functions be inlined again.
func releaseCalls(mod llvm.Module, names []string) {
	kind := llvm.AttributeKindID("noinline")
	for _, name := range names {
		if fn := mod.NamedFunction(name); !fn.IsNil() {
			fn.RemoveEnumFunctionAttribute(kind)
		}
	}
}

// OptimizeReferenceCounts removes a retain of a pointer that the same block
// releases before anything is called. Nothing between them can free an
// object, unwind or look at a count, so the pair changes nothing.
func OptimizeReferenceCounts(mod llvm.Module) {
	retain := mod.NamedFunction("runtime.rcRetain")
	release := mod.NamedFunction("runtime.rcRelease")
	retainAt := mod.NamedFunction("runtime.rcRetainAt")
	if retain.IsNil() || release.IsNil() {
		return
	}
	for _, call := range getUses(retain) {
		if call.IsACallInst().IsNil() || call.CalledValue() != retain {
			continue
		}
		ptr := call.Operand(0)
		for inst := llvm.NextInstruction(call); !inst.IsNil(); inst = llvm.NextInstruction(inst) {
			if inst.IsACallInst().IsNil() {
				continue
			}
			callee := inst.CalledValue()
			if callee == release && inst.Operand(0) == ptr {
				inst.EraseFromParentAsInstruction()
				call.EraseFromParentAsInstruction()
				break
			}
			// A retain frees nothing, and an intrinsic calls no Go code.
			if callee == retain || callee == retainAt && !retainAt.IsNil() ||
				!callee.IsAFunction().IsNil() && strings.HasPrefix(callee.Name(), "llvm.") {
				continue
			}
			break
		}
	}
}
