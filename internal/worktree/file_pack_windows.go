package worktree

import (
	"os"

	"golang.org/x/sys/windows"
)

func packLinked(file *os.File) (bool, error) {
	var st windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &st); err != nil {
		return false, err
	}
	return st.NumberOfLinks != 1, nil
}
