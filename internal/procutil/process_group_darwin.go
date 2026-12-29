package procutil

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// darwinZombieState is SZOMB in XNU's sys/proc.h.
const darwinZombieState = 5

func liveProcessGroupMember(pgid int) (processGroupMember, error) {
	// A single read attempt lets the caller limit retries when the table grows.
	rows, err := unix.SysctlRaw("kern.proc.pgrp", pgid)
	if err != nil {
		return processGroupMember{}, fmt.Errorf("read process group %d: %w", pgid, err)
	}
	if len(rows)%unix.SizeofKinfoProc != 0 {
		return processGroupMember{}, fmt.Errorf("invalid process group %d snapshot size: %d bytes", pgid, len(rows))
	}
	var layout unix.KinfoProc
	const (
		pidOffset   = unsafe.Offsetof(layout.Proc) + unsafe.Offsetof(layout.Proc.P_pid)
		stateOffset = unsafe.Offsetof(layout.Proc) + unsafe.Offsetof(layout.Proc.P_stat)
		groupOffset = unsafe.Offsetof(layout.Eproc) + unsafe.Offsetof(layout.Eproc.Pgid)
	)
	zombieFound := false
	for row := range slices.Chunk(rows, unix.SizeofKinfoProc) {
		if int(binary.NativeEndian.Uint32(row[groupOffset:])) != pgid {
			continue
		}
		state := row[stateOffset]
		if state != darwinZombieState {
			pid := int(binary.NativeEndian.Uint32(row[pidOffset:]))
			return processGroupMember{pid: pid, state: darwinProcessState(state)}, nil
		}
		zombieFound = true
	}
	// A live process may join while the kernel copies the group snapshot.
	err = syscall.Kill(-pgid, 0)
	if errors.Is(err, syscall.ESRCH) || (zombieFound && errors.Is(err, syscall.EPERM)) {
		return processGroupMember{}, nil
	}
	if err == nil {
		return processGroupMember{}, fmt.Errorf("process group %d has a live member outside the snapshot", pgid)
	}
	return processGroupMember{}, fmt.Errorf("check process group %d: %w", pgid, err)
}

func darwinProcessState(state byte) string {
	switch state {
	case 1:
		return "idle"
	case 2:
		return "running"
	case 3:
		return "sleeping"
	case 4:
		return "stopped"
	default:
		return fmt.Sprintf("unknown (%d)", state)
	}
}
