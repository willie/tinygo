package cgo

import "strings"

// CTypeName returns how C spells the type that Go code names _Cgo_name.
func CTypeName(name string) string {
	for line := range strings.Lines(builtinAliasTypedefs) {
		words := strings.Fields(strings.TrimSuffix(strings.TrimSpace(line), ";"))
		if len(words) > 2 && words[0] == "typedef" && words[len(words)-1] == "_Cgo_"+name {
			return strings.Join(words[1:len(words)-1], " ")
		}
	}
	for _, prefix := range []string{"struct_", "union_", "enum_"} {
		if tag, ok := strings.CutPrefix(name, prefix); ok {
			return prefix[:len(prefix)-1] + " " + tag
		}
	}
	return name
}
