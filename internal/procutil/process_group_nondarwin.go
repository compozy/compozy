//go:build !darwin && !windows

package procutil

import "runtime"

func liveProcessGroupMember(pgid int) (processGroupMember, error) {
	if runtime.GOOS != linuxOS {
		return processGroupMember{}, errProcessGroupEnumerationUnavailable
	}
	members, err := linuxProcessGroupMembers(pgid, true)
	if err != nil || len(members) == 0 {
		return processGroupMember{}, err
	}
	return members[0], nil
}
