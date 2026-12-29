//go:build windows

package hostmodel

import (
	"context"
	"syscall"
)

func detect(_ context.Context) (model Model) {
	path, err := syscall.UTF16PtrFromString(`SYSTEM\CurrentControlSet\Services\mssmbios\Data`)
	if err != nil {
		return Model{}
	}
	name, err := syscall.UTF16PtrFromString("SMBiosData")
	if err != nil {
		return Model{}
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return Model{}
	}
	defer func() {
		if syscall.RegCloseKey(key) != nil {
			model = Model{}
		}
	}()

	var size, kind uint32
	if syscall.RegQueryValueEx(key, name, nil, &kind, nil, &size) != nil || kind != syscall.REG_BINARY || size < 8 ||
		size > 1<<20 {
		return Model{}
	}
	data := make([]byte, size)
	if syscall.RegQueryValueEx(key, name, nil, &kind, &data[0], &size) != nil || kind != syscall.REG_BINARY {
		return Model{}
	}
	return parseSMBIOS(data[:size])
}
