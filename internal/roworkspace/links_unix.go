//go:build unix

package roworkspace

import (
	"os"
	"syscall"
)

const readFlags = syscall.O_NONBLOCK

func listable(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && (st.IsDir() || sys.Nlink == 1)
}
func singleLink(_ *os.File, st os.FileInfo) bool { return listable(st) }
