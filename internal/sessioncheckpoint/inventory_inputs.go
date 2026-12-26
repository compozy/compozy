package sessioncheckpoint

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"golang.org/x/sync/errgroup"
)

type inventoryInputs struct {
	status, tracked       []byte
	attributes            *attributeWriter
	trustIndex, checkMode bool
}

// Git replaces the index independently of HEAD. Reject mixed status and staging
// records before the capture can reuse a blob or publish a tree.
func (c checkout) snapshotInventory(
	ctx context.Context, opts CaptureOptions,
) (inventory, []string, []string, error) {
	index, err := c.source.value(ctx, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return inventory{}, nil, nil, err
	}
	before, err := sourceIndexInfo(index)
	if err != nil {
		return inventory{}, nil, nil, err
	}
	files, skipped, rules, err := c.inventory(ctx, opts)
	if err != nil {
		return inventory{}, nil, nil, err
	}
	if head, err := c.source.head(ctx); err != nil {
		return inventory{}, nil, nil, err
	} else if head != c.head {
		return inventory{}, nil, nil, errHeadMoved
	}
	after, err := sourceIndexInfo(index)
	if err != nil {
		return inventory{}, nil, nil, err
	}
	if !sameSourceIndex(before, after) {
		return inventory{}, nil, nil, errIndexMoved
	}
	return files, skipped, rules, nil
}

func sourceIndexInfo(name string) (os.FileInfo, error) {
	info, err := os.Stat(name)
	// A new checkout can have no index until the first staged change.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

func sameSourceIndex(before, after os.FileInfo) bool {
	if before == nil || after == nil {
		return before == nil && after == nil
	}
	first, _ := fileutil.ChangeIdentity(before)
	last, _ := fileutil.ChangeIdentity(after)
	return os.SameFile(before, after) && first == last && before.Size() == after.Size() &&
		before.ModTime().Equal(after.ModTime())
}

// Only the excludes lookup can read global user configuration. The status reader suppresses filters.
func (c checkout) inventoryInputs(parent context.Context) (inventoryInputs, error) {
	var inputs inventoryInputs
	group, ctx := errgroup.WithContext(parent)
	group.SetLimit(4)
	group.Go(func() error {
		status, err := (gitRepo{dir: c.top, excludes: c.source.excludes}).status(ctx, c.scope)
		inputs.status = status
		return err
	})
	group.Go(func() error {
		tracked, err := c.source.run(ctx, "ls-files", "--stage", "-v", "-z", "--", ".")
		if err != nil {
			return err
		}
		inputs.tracked = tracked
		// Keep the additional live input bounded while status scans the checkout.
		const maxParallelIndex = 32 << 20
		if len(tracked) <= maxParallelIndex {
			inputs.attributes, err = c.verificationPaths(ctx, tracked)
		}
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
	if err == nil && inputs.attributes == nil {
		inputs.attributes, err = c.verificationPaths(parent, inputs.tracked)
	}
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
