package fileutil

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
)

// DeliveryDigest never follows links, including a directory that changed after delivery.
func DeliveryDigest(ctx context.Context, root, path string) (digest string, err error) {
	if !filepath.IsAbs(root) || !filepath.IsLocal(path) {
		return "", ErrInvalidPath
	}
	file, err := OpenRegularFile(filepath.Join(root, path))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	h := sha256.New()
	buf := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := file.Read(buf)
		h.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}
