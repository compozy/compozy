package sessionmove

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"path"
	"strconv"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

const manifestLimit = 1 << 20

// Payload streams the manifest first, then each immutable attempt part in order.
func (p *Peer) Payload(ctx context.Context, id string, attempt int64, dst io.Writer, boundary string) error {
	manifest, paths, err := p.Service.Payload(ctx, id, attempt)
	if err != nil {
		return err
	}
	return writePayload(dst, boundary, manifest, paths)
}

func writePayload(dst io.Writer, boundary string, manifest session.MoveManifest, paths []string) error {
	writer := multipart.NewWriter(dst)
	if err := writer.SetBoundary(boundary); err != nil {
		return err
	}
	first, err := writer.CreatePart(partHeader("manifest.json", "application/json"))
	if err != nil {
		return err
	}
	if err := json.MarshalWrite(first, manifest); err != nil {
		return err
	}
	for i, part := range manifest.Parts {
		output, err := writer.CreatePart(partHeader(part.Name, "application/octet-stream"))
		if err != nil {
			return err
		}
		if err := copyPayloadFile(output, paths[i], part.Bytes); err != nil {
			return err
		}
	}
	return writer.Close()
}

func partHeader(name, mediaType string) textproto.MIMEHeader {
	return textproto.MIMEHeader{
		"Content-Type":        {mediaType},
		"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
	}
}

func copyPayloadFile(dst io.Writer, name string, size int64) error {
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.CopyN(dst, file, size)
	return err
}

func (p *Peer) Prepare(ctx context.Context, id, controller, mediaType string, body io.Reader, grant session.MoveGrant) (session.MovePreparedReceipt, error) {
	local := p.Identity()
	if !grant.Local && grant.AccountID != local.AccountID {
		return session.MovePreparedReceipt{}, refusal("move_scope_missing", "The controller belongs to another account.")
	}
	kind, params, err := mime.ParseMediaType(mediaType)
	if err != nil || kind != "multipart/mixed" || params["boundary"] == "" || controller == "" {
		return session.MovePreparedReceipt{}, refusal("invalid_request", "Expected a multipart session move payload.")
	}
	input := multipart.NewReader(body, params["boundary"])
	first, err := input.NextRawPart()
	if err != nil || partName(first) != "manifest.json" {
		return session.MovePreparedReceipt{}, session.ErrMoveConflict
	}
	raw, err := io.ReadAll(io.LimitReader(first, manifestLimit+1))
	if err != nil || len(raw) > manifestLimit {
		return session.MovePreparedReceipt{}, session.ErrMoveConflict
	}
	var manifest session.MoveManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return session.MovePreparedReceipt{}, session.ErrMoveConflict
	}
	if manifest.MoveID != id || manifest.Target.ComputerID != local.ComputerID || manifest.AccountID != local.AccountID {
		return session.MovePreparedReceipt{}, session.ErrMoveConflict
	}
	return p.Service.Prepare(ctx, manifest, controller, func(_ context.Context, expected session.MovePart) (io.ReadCloser, error) {
		part, err := input.NextRawPart()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, session.ErrMoveConflict
			}
			return nil, err
		}
		if partName(part) != expected.Name {
			return nil, session.ErrMoveConflict
		}
		return part, nil
	})
}

func partName(part *multipart.Part) string {
	// Part.FileName drops path segments, which are part of an attachment's identity.
	_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
	return params["filename"]
}

func PayloadAttempt(raw string) (int64, error) {
	attempt, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || attempt < 1 || attempt > 3 {
		return 0, refusal("invalid_request", "A transfer attempt between 1 and 3 is required.")
	}
	return attempt, nil
}

func peerMovePath(id, operation string) string {
	if id == "" {
		return PeerPath + "/" + operation
	}
	if operation == "dismiss" {
		return PeerPath + "/requests/" + path.Base(id) + "/dismiss"
	}
	if operation == "journal" {
		return PeerPath + "/" + path.Base(id)
	}
	return PeerPath + "/" + path.Base(id) + "/" + operation
}

const (
	ControllerHeader = "X-Compozy-Move-Controller"
	ProtocolHeader   = "X-Compozy-Move-Protocol"
)

func checkPeerProtocol(protocol string) error {
	_, err := remoteproto.MoveProtocol(protocol)
	return err
}
