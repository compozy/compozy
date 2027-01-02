package admission

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func windowsBattery() *bool {
	var status struct {
		ac, battery, percent, saver byte
		life, full                  uint32
	}
	get := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")
	ok, _, _ := get.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 || status.ac > 1 {
		return nil
	}
	return new(status.ac == 0)
}
