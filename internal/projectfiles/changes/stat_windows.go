package changes

import (
	"encoding/binary"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func statIdentity(file *os.File, _ os.FileInfo) (string, time.Time, error) {
	var basic [40]byte
	if err := windows.GetFileInformationByHandleEx(
		windows.Handle(file.Fd()),
		windows.FileBasicInfo,
		&basic[0],
		uint32(len(basic)),
	); err != nil {
		return "", time.Time{}, err
	}
	var id [24]byte
	if err := windows.GetFileInformationByHandleEx(
		windows.Handle(file.Fd()),
		windows.FileIdInfo,
		&id[0],
		uint32(len(id)),
	); err != nil {
		return "", time.Time{}, err
	}
	changed := windows.Filetime{
		LowDateTime:  binary.LittleEndian.Uint32(basic[24:28]),
		HighDateTime: binary.LittleEndian.Uint32(basic[28:32]),
	}
	identity := fmt.Sprintf("%x:%d", id, binary.LittleEndian.Uint64(basic[24:32]))
	return identity, time.Unix(0, changed.Nanoseconds()), nil
}
