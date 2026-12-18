package extensionassets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"uuid"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/projectfiles"
)

const (
	MaxImageBytes = 10 << 20
	assetDir      = "assets"
	assetPrefix   = "as_"
)

var (
	ErrOutsideScope = errors.New("asset path outside the extension data directory")
	ErrNotFound     = errors.New("asset not found")
	ErrType         = errors.New("asset must be a PNG, JPEG, WebP or GIF image")
	ErrTooLarge     = errors.New("asset exceeds the 10 MiB image limit")
	assetIDPattern  = regexp.MustCompile(`^as_[0-9a-f]{64}$`)
)

// Scope identifies one extension's asset store.
type Scope struct {
	Home                          config.HomePaths
	Extension, Workspace, Profile string
}

func (s *Scope) open() (scope *os.Root, err error) {
	if s.Workspace == "" || s.Profile == "" {
		return nil, ErrOutsideScope
	}
	dir, err := s.Home.ExtensionDataPath(s.Extension, s.Workspace, s.Profile)
	if err != nil {
		return nil, ErrOutsideScope
	}
	base, err := os.OpenRoot(s.Home.ExtensionDataRoot)
	if err != nil {
		return nil, err
	}
	scope, err = openDirectory(base, filepath.Base(dir))
	if closeErr := base.Close(); closeErr != nil {
		if scope != nil {
			closeErr = errors.Join(closeErr, scope.Close())
		}
		return nil, errors.Join(err, closeErr)
	}
	return scope, err
}

func openDirectory(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, ErrOutsideScope
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := root.Stat(".")
	if err == nil && os.SameFile(before, after) {
		return root, nil
	}
	return nil, errors.Join(ErrOutsideScope, err, root.Close())
}

// ImageType returns a browser-safe raster media type detected from the file content.
func ImageType(data []byte) (string, error) {
	switch media := http.DetectContentType(data); media {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return media, nil
	default:
		return "", ErrType
	}
}

// ReadImage loads at most one image from an already confined file namespace.
func ReadImage(root *os.Root, name string) (data []byte, media string, err error) {
	file, err := projectfiles.OpenRegularFile(root, name)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	data, err = io.ReadAll(io.LimitReader(file, MaxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > MaxImageBytes {
		return nil, "", ErrTooLarge
	}
	media, err = ImageType(data)
	return data, media, err
}

func (s *Scope) id(data []byte) string {
	hash := sha256.New()
	hash.Write([]byte(s.Extension + "\x00" + s.Workspace + "\x00" + s.Profile + "\x00"))
	hash.Write(data)
	return assetPrefix + hex.EncodeToString(hash.Sum(nil))
}

func (s *Scope) Read(id string) (data []byte, media string, err error) {
	if !assetIDPattern.MatchString(id) {
		return nil, "", ErrNotFound
	}
	scope, err := s.open()
	if err != nil {
		return nil, "", errors.Join(ErrNotFound, err)
	}
	defer func() { err = errors.Join(err, scope.Close()) }()
	assets, err := openDirectory(scope, assetDir)
	if err != nil {
		return nil, "", errors.Join(ErrNotFound, err)
	}
	defer func() { err = errors.Join(err, assets.Close()) }()
	info, err := assets.Lstat(id)
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", errors.Join(ErrNotFound, err)
	}
	data, media, err = ReadImage(assets, id)
	if err != nil {
		return nil, "", err
	}
	if s.id(data) != id {
		return nil, "", ErrNotFound
	}
	return data, media, nil
}

type source struct {
	path string
	id   string
	data []byte
}

func (s *Scope) Register(path, thumbnail string) (asset, thumbAsset string, err error) {
	scope, err := s.open()
	if err != nil {
		return "", "", err
	}
	defer func() { err = errors.Join(err, scope.Close()) }()
	full, err := s.readSource(scope, path)
	if err != nil {
		return "", "", err
	}
	var thumb source
	if thumbnail != "" {
		thumb, err = s.readSource(scope, thumbnail)
		if err != nil {
			return "", "", err
		}
	}
	if err := scope.Mkdir(assetDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", "", err
	}
	assets, err := openDirectory(scope, assetDir)
	if err != nil {
		return "", "", err
	}
	defer func() { err = errors.Join(err, assets.Close()) }()
	if err := publish(assets, full); err != nil {
		return "", "", err
	}
	if thumb.id != "" && thumb.id != full.id {
		if err := publish(assets, thumb); err != nil {
			return "", "", err
		}
	}
	err = removeSource(scope, full.path)
	if thumb.path != "" && thumb.path != full.path {
		err = errors.Join(err, removeSource(scope, thumb.path))
	}
	return full.id, thumb.id, err
}

func (s *Scope) readSource(root *os.Root, path string) (source, error) {
	dir, err := filepath.EvalSymlinks(root.Name())
	if err != nil {
		return source{}, err
	}
	rel, err := sourcePath(root.Name(), dir, path)
	if err != nil {
		return source{}, err
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(dir, rel))
	if err != nil {
		return source{}, err
	}
	rel, err = filepath.Rel(dir, resolved)
	if err != nil || !filepath.IsLocal(rel) || rel == assetDir ||
		strings.HasPrefix(rel, assetDir+string(filepath.Separator)) {
		return source{}, ErrOutsideScope
	}
	data, _, err := ReadImage(root, rel)
	if err != nil {
		return source{}, err
	}
	return source{path: rel, id: s.id(data), data: data}, nil
}

func sourcePath(original, resolved, path string) (string, error) {
	if filepath.IsLocal(path) {
		return path, nil
	}
	if filepath.IsAbs(path) {
		for _, dir := range []string{resolved, original} {
			rel, err := filepath.Rel(dir, path)
			if err == nil && filepath.IsLocal(rel) {
				return rel, nil
			}
		}
	}
	return "", ErrOutsideScope
}

func publish(assets *os.Root, file source) (err error) {
	tmp := ".asset-" + uuid.NewV4().String()
	out, err := assets.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, removeSource(assets, tmp)) }()
	_, writeErr := out.Write(file.data)
	if err := errors.Join(writeErr, out.Close()); err != nil {
		return err
	}
	return assets.Rename(tmp, file.id)
}

// RemoveRegistered removes unreferenced files from a caller-owned scope.
func RemoveRegistered(scope *os.Root, ids []string) (err error) {
	if len(ids) == 0 {
		return nil
	}
	assets, err := openDirectory(scope, assetDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, assets.Close()) }()
	for _, id := range ids {
		if !assetIDPattern.MatchString(id) {
			return errors.Join(err, ErrNotFound)
		}
		err = errors.Join(err, removeSource(assets, id))
	}
	return err
}

func removeSource(root *os.Root, path string) error {
	err := root.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
