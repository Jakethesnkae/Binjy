//go:build !linux

package main

func disk(string) (size, free int64, ok bool) { return 0, 0, false }
