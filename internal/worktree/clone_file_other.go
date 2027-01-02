//go:build !darwin && !linux

package worktree

import (
	"os"
	"time"
)

func cloneFile(string, string) error            { return errCloneUnsupported }
func cloneBlocksChanges(string) bool            { return false }
func readIndexStat(*os.File) (indexStat, error) { return indexStat{}, errCloneUnsupported }
func cloneUnavailable(err error) bool           { return err != nil }

func openCloneFile(string) (*os.File, error) { return nil, errCloneUnsupported }

func cloneIdentity(os.FileInfo) (cloneFileIdentity, bool) { return cloneFileIdentity{}, false }

func checkCloneAttributes(*os.File) error     { return nil }
func setCloneTimes(*os.File, time.Time) error { return errCloneUnsupported }
