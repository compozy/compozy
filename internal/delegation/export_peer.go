package delegation

import (
	"context"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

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
	var file *os.File
	if a.path != "" {
		file, err = os.Open(a.path)
		if err != nil {
			respond(w, http.StatusServiceUnavailable, &Answer{})
			return
		}
		defer func() { _ = file.Close() }()
	}
	w.Header().Set(proofHeader, proof)
	w.Header().Set(deviceHeader, string(device))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	if err := binary.Write(w, binary.BigEndian, int64(len(raw))); err != nil {
		return
	}
	if _, err := w.Write(raw); err != nil {
		return
	}
	if a.body != "" {
		_, _ = io.WriteString(w, a.body)
	}
	if file != nil {
		_, _ = io.CopyN(w, file, a.Part.Size)
	}
}

func (c *Client) readExport(
	ctx context.Context,
	id remoteproto.ComputerID,
	request, path string,
	resp *http.Response,
) (Answer, error) {
	var size int64
	if err := binary.Read(resp.Body, binary.BigEndian, &size); err != nil || size <= 0 || size > maxControl {
		return Answer{}, errInvalid
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(resp.Body, raw); err != nil {
		return Answer{}, err
	}
	device := remoteproto.DeviceID(resp.Header.Get(deviceHeader))
	if err := c.Host.VerifyExport(ctx, id, device, request, resp.Header.Get(proofHeader), raw); err != nil {
		return Answer{}, err
	}
	var a Answer
	if err := decode(string(raw), &a); err != nil {
		return Answer{}, err
	}
	if a.Part == nil {
		return a, nil
	}
	part := a.Part
	if path == "" || part.Size < 0 {
		return Answer{}, errInvalid
	}
	switch part.Kind {
	case factsPart:
		if part.Size > maxFacts {
			return Answer{}, errInvalid
		}
	case filesPart:
		if part.Size > worktree.MaxPackBytes {
			return Answer{}, errInvalid
		}
	case bundlePart:
		if a.Limit > 0 && part.Size > a.Limit {
			return Answer{}, &worktree.ErrCodeTooLarge{Size: part.Size, Limit: a.Limit}
		}
		if c.BundleLimit > 0 && part.Size > c.BundleLimit {
			return Answer{}, &worktree.ErrCodeTooLarge{Size: part.Size, Limit: c.BundleLimit}
		}
	default:
		return Answer{}, errInvalid
	}
	if part.Digest == "" {
		return Answer{}, errInvalid
	}
	if err := receivePart(filepath.Dir(path), path, part, resp.Body); err != nil {
		return Answer{}, errors.Join(err, ctx.Err())
	}
	return a, nil
}
