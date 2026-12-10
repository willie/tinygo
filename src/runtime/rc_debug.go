//go:build gc.rc && rcdebug

package runtime

// rcDebug makes a count operation on freed memory fatal and fills freed
// objects with 0xAA.
const rcDebug = true
