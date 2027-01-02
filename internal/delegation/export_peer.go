package delegation

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	exportOp     = "export"
	closeOp      = "close"
	factsPart    = "facts"
	deviceHeader = "X-Compozy-Delegation-Device"
)

// A length prefix keeps large manifests outside HTTP headers. Verify the signed metadata before writing bytes.
func (p *Peer) writeExport(
	ctx context.Context,
	w http.ResponseWriter,
	source remoteproto.ComputerID,
	request string,
	a *Answer,
) {
	raw, err := json.Marshal(a, json.Deterministic(true))
	if err != nil || len(raw) > maxControl {
		respond(w, http.StatusInternalServerError, &Answer{})
		return
	}
	proof, device, err := p.Host.SignExport(ctx, source, request, raw)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, &Answer{})
		return
	}
	var body io.Reader
	if a.path != "" {
		file, err := p.openExport(source, a.path)
		if err != nil {
			respond(w, http.StatusServiceUnavailable, &Answer{})
			return
		}
		defer closePeerStream(ctx, file)
		body = file
	} else if a.body != "" {
		body = strings.NewReader(a.body)
	}
	w.Header().Set(proofHeader, proof)
	w.Header().Set(deviceHeader, string(device))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	writeExportFrame(w, raw, a.Part, body)
}

func (p *Peer) openExport(source remoteproto.ComputerID, path string) (*os.File, error) {
	root := filepath.Join(p.Target.Home, "delegations", string(source))
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, os.ErrPermission
	}
	return os.OpenInRoot(root, rel)
}

// Abort the HTTP stream after a short write. A normal end would acknowledge an incomplete export.
func writeExportFrame(w io.Writer, raw []byte, part *Part, body io.Reader) {
	if err := binary.Write(w, binary.BigEndian, int64(len(raw))); err != nil {
		panic(http.ErrAbortHandler)
	}
	if _, err := io.Copy(w, bytes.NewReader(raw)); err != nil {
		panic(http.ErrAbortHandler)
	}
	if body != nil {
		if _, err := io.CopyN(w, body, part.Size); err != nil {
			panic(http.ErrAbortHandler)
		}
	}
}

// A short body can mean a lost tunnel. Digest, storage and signature errors stay local.
type exportReader struct {
	body      io.Reader
	remaining int64
	current   func() bool
}

func (r *exportReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	r.remaining -= int64(n)
	if err != nil && (!errors.Is(err, io.EOF) || r.remaining > 0) && !r.current() {
		return n, computers.ErrOffline
	}
	return n, err
}

func (c *Client) readExport(
	ctx context.Context,
	link computers.Link,
	request, path string,
	resp *http.Response,
) (Answer, error) {
	var size int64
	body := &exportReader{body: resp.Body, remaining: 8, current: func() bool { return link.Current(ctx) }}
	if err := binary.Read(body, binary.BigEndian, &size); err != nil {
		return Answer{}, err
	}
	if size <= 0 || size > maxControl {
		return Answer{}, errInvalid
	}
	raw := make([]byte, size)
	body.remaining = size
	if _, err := io.ReadFull(body, raw); err != nil {
		return Answer{}, err
	}
	device := remoteproto.DeviceID(resp.Header.Get(deviceHeader))
	if err := c.Host.VerifyExport(ctx, link.ID(), device, request, resp.Header.Get(proofHeader), raw); err != nil {
		return Answer{}, err
	}
	var a Answer
	if err := decode(string(raw), &a); err != nil {
		return Answer{}, err
	}
	if a.Part == nil {
		return a, nil
	}
	if err := c.validateExportPart(&a, path); err != nil {
		return Answer{}, err
	}
	part := a.Part
	body.remaining = part.Size
	if err := receivePart(filepath.Dir(path), path, part, body); err != nil {
		return Answer{}, errors.Join(err, ctx.Err())
	}
	return a, nil
}

func (c *Client) validateExportPart(a *Answer, path string) error {
	part := a.Part
	if path == "" || part.Size < 0 {
		return errInvalid
	}
	switch part.Kind {
	case factsPart:
		if part.Size > maxFacts {
			return errInvalid
		}
	case filesPart:
		if part.Size > worktree.MaxPackBytes {
			return errInvalid
		}
	case bundlePart:
		if a.Limit > 0 && part.Size > a.Limit {
			return &worktree.ErrCodeTooLarge{Size: part.Size, Limit: a.Limit}
		}
		if c.BundleLimit > 0 && part.Size > c.BundleLimit {
			return &worktree.ErrCodeTooLarge{Size: part.Size, Limit: c.BundleLimit}
		}
	default:
		return errInvalid
	}
	if part.Digest == "" {
		return errInvalid
	}
	return nil
}
