package browser

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sync"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	MaxUploadFiles                           = 20
	MaxUploadBytes                           = 50 << 20
	MaxUploadTotal                           = 256 << 20
	MaxIncognitoDownload                     = 64 << 20
	MaxPDFBytes                              = 100 << 20
	ErrorCodeWorkspaceAccessDenied ErrorCode = "workspace_access_denied"
)

func uploadDenied() error {
	return failure(ErrorCodeWorkspaceAccessDenied, "Select a regular file in an authorized workspace directory.")
}
func uploadLimit() error {
	return failure(
		ErrorCodeResultTooLarge,
		"Select at most 20 files. Each file must fit in 50 MiB. The total limit is 256 MiB.",
	)
}

type UploadChooser struct {
	mu      sync.Mutex
	current FileChooser
}

func (u *UploadChooser) Set(chooser FileChooser) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.current = chooser
}

type UploadFile struct {
	Name    string
	Size    int64
	Content io.Reader
}

// WithFiles holds descriptors through the callback. Consumers copy from
// Content, never from a re-opened path. The first root is the workspace.
func (u *UploadChooser) WithFiles(
	ctx context.Context,
	id string,
	roots, paths []string,
	consume func(context.Context, []UploadFile) error,
) (err error) {
	u.mu.Lock()
	live := u.current
	u.mu.Unlock()
	if id == "" || id != live.ChooserID {
		return failure(ErrorCodeNoFileChooser, "Select a live file chooser.")
	}
	if len(paths) == 0 || len(paths) > MaxUploadFiles || len(paths) > 1 && !live.Multiple {
		return uploadLimit()
	}
	var opened []*os.File
	defer func() {
		for _, f := range opened {
			err = errors.Join(err, f.Close())
		}
	}()
	files := make([]UploadFile, 0, len(paths))
	var total int64
	for _, name := range paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, openErr := openUpload(ctx, roots, name)
		if openErr != nil {
			return openErr
		}
		opened = append(opened, f)
		info, statErr := f.Stat()
		if statErr != nil || !info.Mode().IsRegular() {
			return uploadDenied()
		}
		total += info.Size()
		if info.Size() > MaxUploadBytes || total > MaxUploadTotal {
			return uploadLimit()
		}
		files = append(files, UploadFile{filepath.Base(name), info.Size(), io.LimitReader(f, info.Size())})
	}
	u.mu.Lock()
	if u.current.ChooserID != id {
		u.mu.Unlock()
		return failure(ErrorCodeNoFileChooser, "The file chooser expired.")
	}
	u.current = FileChooser{}
	u.mu.Unlock()
	return consume(ctx, files)
}

func openUpload(ctx context.Context, roots []string, path string) (*os.File, error) {
	if path == "" || filepath.Clean(path) != path {
		return nil, uploadDenied()
	}
	for i, dir := range roots {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		canonical, err := fileutil.CanonicalExistingDirectoryExact(dir)
		if err != nil {
			continue
		}
		local := path
		if filepath.IsAbs(path) {
			local, err = filepath.Rel(dir, path)
			if err != nil || !filepath.IsLocal(local) {
				local, err = filepath.Rel(canonical, path)
			}
		} else if i != 0 {
			continue
		}
		if err != nil || !filepath.IsLocal(local) {
			continue
		}
		root, err := os.OpenRoot(canonical)
		if err != nil {
			return nil, uploadDenied()
		}
		f, openErr := fileutil.OpenRegularFileAt(ctx, root, local)
		closeErr := root.Close()
		if openErr != nil {
			return nil, errors.Join(uploadDenied(), ctx.Err(), closeErr)
		}
		if closeErr != nil {
			return nil, errors.Join(closeErr, f.Close())
		}
		return f, nil
	}
	return nil, uploadDenied()
}

type VolatileDownload struct {
	mu     sync.Mutex
	data   []byte
	closed bool
}

var _ io.WriteCloser = (*VolatileDownload)(nil)
var _ io.WriterTo = (*VolatileDownload)(nil)

func (v *VolatileDownload) Write(p []byte) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return 0, io.ErrClosedPipe
	}
	if len(p) > MaxIncognitoDownload-len(v.data) {
		return 0, failure(ErrorCodeResultTooLarge, "Incognito downloads cannot exceed 64 MiB.")
	}
	v.data = append(v.data, p...)
	return len(p), nil
}
func (v *VolatileDownload) WriteTo(w io.Writer) (int64, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return 0, io.ErrClosedPipe
	}
	return bytes.NewReader(v.data).WriteTo(w)
}
func (v *VolatileDownload) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	clear(v.data)
	v.data = nil
	v.closed = true
	return nil
}

// PDFCache holds only the currently verified main document of one tab.
type PDFCache struct {
	mu            sync.Mutex
	tab, id, name string
	data          []byte
}
type PDFDocument struct {
	Content                            io.Reader
	ContentType, ContentSecurityPolicy string
}

func (c *PDFCache) Store(tab, contentType, name string, mainFrame bool, body io.Reader) (string, error) {
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || tab == "" || !mainFrame || media != mimePDF {
		return "", denied()
	}
	data, err := io.ReadAll(io.LimitReader(body, MaxPDFBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxPDFBytes {
		return "", failure(ErrorCodeResultTooLarge, "PDF files cannot exceed 100 MiB.")
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return "", denied()
	}
	var token [24]byte
	if _, err = rand.Read(token[:]); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tab, c.id, c.name, c.data = tab, hex.EncodeToString(token[:]), name, data
	return c.id, nil
}
func (c *PDFCache) Get(tab, id string) (PDFDocument, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id == "" || c.id != id || tab != c.tab {
		return PDFDocument{}, denied()
	}
	return PDFDocument{bytes.NewReader(c.data), mimePDF, "sandbox"}, nil
}
func (c *PDFCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tab, c.id, c.name, c.data = "", "", "", nil
}
