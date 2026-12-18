package session

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func checkoutFileID(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		_ = f.Close()
		return "", err
	}
	return fmt.Sprintf(
		"%d:%d:%d:%d",
		info.VolumeSerialNumber,
		info.FileIndexHigh,
		info.FileIndexLow,
		info.CreationTime.Nanoseconds(),
	), f.Close()
}
