package sessioncheckpoint

import (
	"context"
	"errors"
	"path"
	"strings"

	"golang.org/x/sync/errgroup"
)

type inventoryInputs struct {
	status, tracked       []byte
	trustIndex, checkMode bool
}

// Read the index, worktree and repository options independently. Only the excludes
// lookup can read global user configuration. The status reader also suppresses filters.
func (c checkout) inventoryInputs(ctx context.Context) (inventoryInputs, error) {
	var inputs inventoryInputs
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	group.Go(func() error {
		status, err := (gitRepo{dir: c.top, excludes: c.source.excludes}).status(ctx, c.scope)
		inputs.status = status
		return err
	})
	group.Go(func() error {
		tracked, err := c.source.run(ctx, "ls-files", "--stage", "-v", "-z", "--", ".")
		inputs.tracked = tracked
		return err
	})
	group.Go(func() error {
		trust, err := c.trustsIndex(ctx)
		inputs.trustIndex = trust
		return err
	})
	group.Go(func() error {
		mode, err := c.source.value(ctx, "config", "--bool", "--get", "--default=true", "core.fileMode")
		inputs.checkMode = mode == "false"
		return err
	})
	err := group.Wait()
	return inputs, err
}

// Porcelain paths start at the repository root. Index paths start at the session directory.
func (c checkout) statusPaths(raw []byte, files *inventory) (map[string]bool, map[string]bool, error) {
	changed := make(map[string]bool)
	rules := make(map[string]bool)
	for record := range strings.SplitSeq(string(raw), "\x00") {
		if record == "" {
			continue
		}
		if len(record) < 4 || record[2] != ' ' {
			return nil, nil, errors.New("invalid checkpoint status record")
		}
		name := record[3:]
		if c.scope != "." {
			// Git can collapse an ignored subtree to an ancestor directory.
			if record[:2] == "!!" && (strings.TrimSuffix(name, "/") == c.scope ||
				strings.HasSuffix(name, "/") && strings.HasPrefix(c.scope, name)) {
				continue
			}
			var ok bool
			name, ok = strings.CutPrefix(name, c.scope+"/")
			if !ok {
				return nil, nil, ErrSkippedPathConflict
			}
		}
		name = strings.TrimSuffix(name, "/")
		if path.Base(name) == gitIgnoreFile {
			rules[path.Dir(name)] = true
		}
		switch record[:2] {
		case "!!":
			// An ignored file does not make a checkout dirty.
		case "??":
			files.entries[name] = treeEntry{}
			files.dirty = true
		default:
			changed[name] = true
			files.dirty = true
		}
	}
	return changed, rules, nil
}
