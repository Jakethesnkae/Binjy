//go:build ios

package main

import "C"

// MizlyOpen starts Mizly if it isn't running, and gives its address, or "!" and what went wrong. Whoever calls frees the text.
//
//export MizlyOpen
func MizlyOpen(folder *C.char) *C.char {
	at, err := openInside(C.GoString(folder))
	if err != nil {
		return C.CString("!" + err.Error())
	}
	return C.CString(at)
}
