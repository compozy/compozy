package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// CDP returns the complete cached resource in a single frame. Only request
// images whose declared size fits, and check the actual size before storage.
const menuImageLimit = 8 << 20

type menuResourceTree struct {
	Frame     struct{ ID string }
	Resources []struct {
		URL, Type, MimeType string
		ContentSize         float64
		Failed, Canceled    bool
	}
	ChildFrames []menuResourceTree
}

func (t *liveTab) cachedMenuImage(ctx context.Context, session, frame, address string) bool {
	var tree struct{ FrameTree menuResourceTree }
	if err := t.driver.Call(ctx, session, 0, "Page.getResourceTree", nil, &tree); err != nil {
		return false
	}
	return tree.FrameTree.containsImage(frame, address)
}

func (tree *menuResourceTree) containsImage(frame, address string) bool {
	if tree.Frame.ID != frame {
		for i := range tree.ChildFrames {
			if tree.ChildFrames[i].containsImage(frame, address) {
				return true
			}
		}
		return false
	}
	for _, r := range tree.Resources {
		if r.URL != address || r.Type != "Image" || r.Failed || r.Canceled {
			continue
		}
		raster := strings.HasPrefix(r.MimeType, "image/") && r.MimeType != "image/svg+xml"
		if raster && r.ContentSize > 0 && r.ContentSize <= menuImageLimit {
			return true
		}
	}
	return false
}

func (s *Stream) saveMenuImage(ctx context.Context, epoch uint64, id string) error {
	t, v := s.tab, s.viewer
	c := v.hub.control
	c.mu.Lock()
	m, err := c.consumeMenuLocked(v, id, menuSaveImage)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	job := mediaTransfer{imageURL: m.image, frame: m.frame, session: m.session, document: m.document}
	if !t.profile.Ephemeral && !c.page.gestures.agentActed {
		job.cause = &pageCause{actor: v.actor, viewer: v, client: m.client, id: m.id, at: time.Now()}
	}
	c.mu.Unlock()
	if epoch != m.epoch || t.control != c || job.imageURL == "" || ctx.Err() != nil {
		return staleRef()
	}
	job.name = t.downloadName("", job.imageURL)
	if job.document != t.frameGeneration(job.frame) {
		return staleRef()
	}
	job.generation = t.driver.DriverGeneration()
	job.id = newTransferID()
	t.startTransfer(ctx, job)
	return nil
}

// Read only the resource that Chromium already has for this frame. Never
// issue an HTTP request for an image address supplied by a page or client.
func (t *liveTab) transferMenuImage(ctx context.Context, job mediaTransfer) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if !job.valid(t) || t.loginPinned() || !t.cachedMenuImage(ctx, job.session, job.frame, job.imageURL) {
		return staleRef()
	}
	var body struct {
		Base64Encoded bool
		Content       string
	}
	params := map[string]string{fieldFrameID: job.frame, fieldURL: job.imageURL}
	if err := t.driver.Call(ctx, job.session, 0, "Page.getResourceContent", params, &body); err != nil {
		return err
	}
	if !body.Base64Encoded || body.Content == "" ||
		len(body.Content) > base64.StdEncoding.EncodedLen(menuImageLimit) ||
		!job.valid(t) ||
		t.loginPinned() {
		return denied()
	}
	raw, err := base64.StdEncoding.DecodeString(body.Content)
	if err != nil || len(raw) == 0 || len(raw) > menuImageLimit {
		return denied()
	}
	event, err := t.storeDownload(ctx, job.name, bytes.NewReader(raw))
	if err == nil && (!job.valid(t) || t.loginPinned() || ctx.Err() != nil) {
		err = staleRef()
	}
	if err != nil {
		return errors.Join(err, t.discardTransfer(ctx, event))
	}
	event.Size, event.TransferID = int64(len(raw)), job.id
	if t.profile.Ephemeral {
		t.mu.Lock()
		t.media.latest = event
		t.mu.Unlock()
	}
	t.sendDownload(event, job.cause)
	return nil
}
