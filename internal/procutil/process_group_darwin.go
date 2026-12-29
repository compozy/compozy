package procutil

import (
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

// darwinZombieState is SZOMB in XNU's sys/proc.h.
const darwinZombieState = 5

func liveProcessGroupMember(pgid int) (processGroupMember, error) {
	rows, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	if err != nil {
		return processGroupMember{}, fmt.Errorf("read process group %d: %w", pgid, err)
	}
	zombieFound := false
	for i := range rows {
		row := &rows[i]
		if int(row.Eproc.Pgid) != pgid {
			continue
		}
		if row.Proc.P_stat != darwinZombieState {
			return processGroupMember{pid: int(row.Proc.P_pid), state: darwinProcessState(row.Proc.P_stat)}, nil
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

func darwinProcessState(state int8) string {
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
