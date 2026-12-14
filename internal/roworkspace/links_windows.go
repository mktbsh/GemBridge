package roworkspace

import (
	"os"
	"syscall"
)

const readFlags = 0

// Windows requires an open handle to determine the link count.
func listable(st os.FileInfo) bool {
	attr, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && attr.FileAttributes&(syscall.FILE_ATTRIBUTE_REPARSE_POINT|syscall.FILE_ATTRIBUTE_HIDDEN) == 0
}

func singleLink(f *os.File, st os.FileInfo) bool {
	var info syscall.ByHandleFileInformation
	return listable(st) && syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info) == nil && info.NumberOfLinks == 1
}
