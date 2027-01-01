package fileutil

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
)

const maxDeliveryDigestSize = 64 << 20

// DeliveryDigest returns only the size when the size changed or the file exceeds 64 MiB.
// The stat and the bounded read use the same file handle without following links.
func DeliveryDigest(
	ctx context.Context, root, path string, expectedSize *int64,
) (digest string, size int64, err error) {
	if !filepath.IsAbs(root) || !filepath.IsLocal(path) {
		return "", 0, ErrInvalidPath
	}
	file, info, err := openRegularFile(filepath.Join(root, path))
	if err != nil {
		return "", 0, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	size = info.Size()
	if size > maxDeliveryDigestSize || (expectedSize != nil && size != *expectedSize) {
		return "", size, nil
	}
	h := sha256.New()
	buf := make([]byte, 64<<10)
	for remaining := size; remaining > 0; {
		if err := ctx.Err(); err != nil {
			return "", size, err
		}
		n, err := io.ReadFull(file, buf[:min(int64(len(buf)), remaining)])
		if err != nil {
			return "", size, err
		}
		h.Write(buf[:n])
		remaining -= int64(n)
	}
	current, err := file.Stat()
	if err != nil {
		return "", size, err
	}
	if current.Size() != size || !info.ModTime().Equal(current.ModTime()) {
		return "", current.Size(), nil
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}
