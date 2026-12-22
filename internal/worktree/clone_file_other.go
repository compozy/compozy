//go:build !darwin && !linux

package worktree

import "os"

func cloneFile(string, string) error            { return errCloneUnsupported }
func cloneImmutable(string) bool                { return false }
func readIndexStat(*os.File) (indexStat, error) { return indexStat{}, errCloneUnsupported }
func cloneUnavailable(err error) bool           { return err != nil }
