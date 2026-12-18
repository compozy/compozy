package fileutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// OpenParentDirectoryAt walks from the held root without following symlinks.
// The caller owns the returned directory and retains ownership of root.
func OpenParentDirectoryAt(ctx context.Context, root *os.Root, local string) (*Directory, string, error) {
	return openParentDirectoryAt(ctx, root, local, openIntentMutate)
}

// OpenRegularFileAt opens an existing regular file without following links under root.
func OpenRegularFileAt(ctx context.Context, root *os.Root, local string) (*os.File, error) {
	dir, leaf, err := openParentDirectoryAt(ctx, root, local, openIntentRead)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	file, err := dir.OpenRegularFile(leaf)
	if err = errors.Join(err, dir.Close(), ctx.Err()); err != nil {
		if file != nil {
			return nil, closeFileWithError(file, err)
		}
		return nil, err
	}
	return file, nil
}

func openParentDirectoryAt(
	ctx context.Context,
	root *os.Root,
	local string,
	intent openIntent,
) (*Directory, string, error) {
	if root == nil || !filepath.IsLocal(local) || filepath.Clean(local) != local {
		return nil, "", ErrInvalidPath
	}
	leaf := filepath.Base(local)
	if err := validateChildName(leaf); err != nil {
		return nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	file, err := root.Open(".")
	if err != nil {
		return nil, "", fmt.Errorf("fileutil: open root directory: %w", err)
	}
	dir := &Directory{file: file}
	if err := ctx.Err(); err != nil {
		return nil, "", errors.Join(err, dir.Close())
	}
	parent := filepath.Dir(local)
	if parent == "." {
		if runtime.GOOS == "windows" && intent == openIntentMutate {
			// An empty NT relative name reopens the same handle with directory flush rights.
			writable, err := openNoFollowAt(file, "", entryDirectory, intent)
			if err = errors.Join(err, dir.Close(), ctx.Err()); err != nil {
				if writable != nil {
					return nil, "", closeFileWithError(writable, err)
				}
				return nil, "", err
			}
			dir = &Directory{file: writable}
		}
		return dir, leaf, nil
	}
	parts := strings.Split(parent, string(filepath.Separator))
	for i, part := range parts {
		access := openIntentRead
		if i == len(parts)-1 {
			access = intent
		}
		next, err := dir.openDirectory(part, access)
		if err = errors.Join(err, dir.Close(), ctx.Err()); err != nil {
			return nil, "", errors.Join(err, next.Close())
		}
		dir = next
	}
	return dir, leaf, nil
}
