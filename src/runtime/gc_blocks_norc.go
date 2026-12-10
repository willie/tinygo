//go:build (gc.conservative || gc.precise) && !gc.rc

package runtime

import "unsafe"

// The block heap calls these only with -gc=rc. See rc.go.

func rcFindHead(b gcBlock) gcBlock { return b }

func rcFindStart(b gcBlock) gcBlock { return b }

func rcNoteObject(start, head gcBlock) {}

func rcHeapAddresses() {}

func rcGrowMetadata(oldMetadataStart unsafe.Pointer, oldEndBlock gcBlock) {}
