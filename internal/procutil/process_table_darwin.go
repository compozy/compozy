package procutil

import (
	"sync"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

type sysctlByName func(name string, rows *unix.KinfoProc, size *uintptr, newValue uintptr, newSize uintptr) int32

var darwinSysctlByName = sync.OnceValues(func() (sysctlByName, error) {
	library, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	address, err := purego.Dlsym(library, "sysctlbyname")
	if err != nil {
		return nil, err
	}
	var read sysctlByName
	purego.RegisterFunc(&read, address)
	return read, nil
})

type darwinProcessTable struct{ rows []unix.KinfoProc }

var darwinTables sync.Pool

func acquireDarwinTable() *darwinProcessTable {
	table, ok := darwinTables.Get().(*darwinProcessTable)
	if !ok {
		return &darwinProcessTable{}
	}
	return table
}

func (t *darwinProcessTable) release() {
	// The kernel can return pointers in KinfoProc. Keep no process data between scans.
	clear(t.rows[:cap(t.rows)])
	darwinTables.Put(t)
}

func (t *darwinProcessTable) read() ([]unix.KinfoProc, error) {
	const name = "kern.proc.all"
	if cap(t.rows) > 0 {
		if read, err := darwinSysctlByName(); err == nil {
			rows := t.rows[:cap(t.rows)]
			capacity := uintptr(len(rows)) * unix.SizeofKinfoProc
			size := capacity
			if read(name, &rows[0], &size, 0, 0) == 0 && size <= capacity && size%unix.SizeofKinfoProc == 0 {
				t.rows = rows[:size/unix.SizeofKinfoProc]
				return t.rows, nil
			}
		}
	}
	// The system reader sizes the first buffer and retries if the table grows.
	rows, err := unix.SysctlKinfoProcSlice(name)
	if err != nil {
		return nil, err
	}
	t.rows = rows
	return t.rows, nil
}
