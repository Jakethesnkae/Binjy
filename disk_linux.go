package main

import "syscall"

// disk says how big the disk with this folder is, and how much of it is free.
func disk(folder string) (size, free int64, ok bool) {
	var d syscall.Statfs_t
	if syscall.Statfs(folder, &d) != nil {
		return 0, 0, false
	}
	return int64(d.Blocks) * int64(d.Bsize), int64(d.Bavail) * int64(d.Bsize), true
}
