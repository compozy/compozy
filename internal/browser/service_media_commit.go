package browser

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"image/png"
	"log/slog"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

type MediaStyleChange struct {
	TargetID string `json:"target_id"`
	Selector string `json:"selector"`
	Property string `json:"property"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

type MediaRecord struct {
	ID               string             `json:"id"`
	Kind             string             `json:"kind"`
	TabID            string             `json:"tab_id"`
	PageURL          string             `json:"page_url"`
	PageTitle        string             `json:"page_title"`
	Comment          string             `json:"comment"`
	TargetSummary    string             `json:"target_summary"`
	StyleChanges     []MediaStyleChange `json:"style_changes,omitempty"`
	Elements         []MediaDetail      `json:"elements,omitempty"`
	RegionCount      int                `json:"region_count,omitempty"`
	StrokeCount      int                `json:"stroke_count,omitempty"`
	AttachmentID     string             `json:"attachment_id,omitempty"`
	ScreenshotFailed bool               `json:"screenshot_failed,omitempty"`
	record           AnnotationRecord
}

type MediaDetail struct {
	Selector      string `json:"selector"`
	TagName       string `json:"tag_name"`
	Text          string `json:"text,omitempty"`
	OuterHTML     string `json:"outer_html,omitempty"`
	ComponentName string `json:"component_name,omitempty"`
	Source        string `json:"source,omitempty"`
}

func (s *mediaAnnotation) selected(r MediaCommit) ([]MediaElement, error) {
	if strings.TrimSpace(r.TargetSession) == "" || utf8.RuneCountInString(r.Comment) > 8000 ||
		len(r.Elements)+len(r.TargetIDs) > MaxAnnotationElements {
		return nil, invalidAction()
	}
	ids := r.TargetIDs
	for _, element := range r.Elements {
		ids = append(ids, element.TargetID)
	}
	seen := map[string]bool{}
	selected := make([]MediaElement, 0, len(ids))
	for _, id := range ids {
		elem, ok := s.picked[id]
		if !ok || seen[id] {
			return nil, staleRef()
		}
		seen[id] = true
		selected = append(selected, elem)
	}
	return selected, nil
}

func (m *Manager) commitMedia(ctx context.Context, t *liveTab, a Actor, r MediaCommit) (out MediaRecord, err error) {
	s := &t.media.annotation
	if t.profile.Ephemeral && (!r.Confirm || !a.IsOperator) {
		return out, failure(
			ErrorCodeIncognitoPersistenceDenied,
			"Confirm the transfer to the session before you attach a private image.",
		)
	}
	defer func() {
		err = errors.Join(err, s.cancel(a, r.Session))
		if notifyErr := t.hub.BroadcastControl(); notifyErr != nil {
			slog.Debug("Cannot send the annotation state", fieldTabID, t.id)
		}
	}()
	elements, err := s.selected(r)
	if err != nil {
		return out, err
	}
	out, req, err := t.commitElements(a, r, elements)
	if err != nil {
		return out, err
	}
	var image AnnotationCapture
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err = t.control.mutate(ctx, a, s.epoch, func(ctx context.Context, _ uint64) error {
		var captureErr error
		image, captureErr = t.captureAnnotation(ctx, r, elements)
		return captureErr
	})
	if err != nil {
		return out, err
	}
	if s.refsSeq != t.control.Refs().annotationSequence() {
		return out, staleRef()
	}
	out.ScreenshotFailed = image.ScreenshotFailed
	if !image.ScreenshotFailed {
		writer := m.cfg.Media.Attachments
		if writer == nil {
			return out, denied()
		}
		out.AttachmentID, err = writer.StorePNG(
			ctx,
			a.ProfileID,
			a.WorkspaceID,
			r.TargetSession,
			out.ID+pngExtension,
			image.PNG,
		)
		if err != nil {
			return out, err
		}
		if !t.profile.Ephemeral {
			if _, err = m.storeMedia(
				ctx,
				a,
				t.id,
				"annotation",
				out.ID+pngExtension,
				"image/png",
				bytes.NewReader(image.PNG),
			); err != nil {
				return out, err
			}
		}
	}
	out.record = AnnotationRecord{
		ID:                      out.ID,
		TabID:                   t.id,
		PageURL:                 out.PageURL,
		PageTitle:               out.PageTitle,
		AttachmentID:            out.AttachmentID,
		CommitAnnotationRequest: req,
	}
	return out, nil
}

func (t *liveTab) captureAnnotation(
	ctx context.Context,
	r MediaCommit,
	elems []MediaElement,
) (AnnotationCapture, error) {
	var crop AnnotationRect
	marks := r.Marks
	for _, elem := range elems {
		q, err := t.mediaQuad(ctx, elem.target.SessionID, elem.target.Binding.BackendNodeID)
		if err != nil {
			return AnnotationCapture{}, staleRef()
		}
		box := quadRect(q)
		if box.Width <= 0 || box.Height <= 0 {
			continue
		}
		marks.Rectangles = append(marks.Rectangles, box)
	}
	switch {
	case r.Region != nil:
		crop = *r.Region
	case len(marks.Strokes) > 0 || len(marks.Rectangles) == 0:
		if len(elems) > 0 && len(marks.Strokes) == 0 {
			return AnnotationCapture{ScreenshotFailed: true}, nil
		}
		v := t.pageViewport()
		crop = AnnotationRect{Width: float64(v.Width), Height: float64(v.Height)}
	default:
		crop = marks.Rectangles[0]
		for _, b := range marks.Rectangles[1:] {
			right := math.Max(crop.X+crop.Width, b.X+b.Width)
			bottom := math.Max(crop.Y+crop.Height, b.Y+b.Height)
			crop.X = math.Min(crop.X, b.X)
			crop.Y = math.Min(crop.Y, b.Y)
			crop.Width = right - crop.X
			crop.Height = bottom - crop.Y
		}
	}
	if _, err := crop.pixels(1); err != nil {
		return AnnotationCapture{}, err
	}
	data, err := t.capture(ctx, captureCrop)
	if err != nil {
		return AnnotationCapture{}, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return AnnotationCapture{}, err
	}
	dpr := float64(cfg.Width) / float64(t.pageViewport().Width)
	return CompositeStreamedAnnotationMarks(data, crop, dpr, marks)
}

func (t *liveTab) commitElements(
	a Actor,
	r MediaCommit,
	elements []MediaElement,
) (MediaRecord, CommitAnnotationRequest, error) {
	s := &t.media.annotation
	info := t.snapshot()
	clean := func(value string) string { return internalToken.ReplaceAllString(t.values.Scrub(value), redacted) }
	out := MediaRecord{
		ID:            "ann_" + rand.Text(),
		Kind:          "browser-annotation",
		TabID:         t.id,
		PageURL:       clean(info.URL),
		PageTitle:     clean(info.Title),
		Comment:       clean(r.Comment),
		TargetSummary: "Page",
		RegionCount:   len(r.Marks.Rectangles),
		StrokeCount:   len(r.Marks.Strokes),
	}
	if r.Region != nil {
		out.RegionCount++
	}
	req := CommitAnnotationRequest{SessionID: r.TargetSession, Comment: out.Comment}
	for i, elem := range elements {
		if i == 0 {
			out.TargetSummary = elem.Summary
		}
		req.Elements = append(req.Elements, elem.target)
		out.Elements = append(
			out.Elements,
			MediaDetail{
				Selector: elem.Selector, TagName: elem.TagName, Text: elem.Name, OuterHTML: elem.HTML,
				ComponentName: elem.Component, Source: elem.Source,
			},
		)
	}
	changes, err := s.engine.Commit(a, r.Session, s.doc, req)
	if err != nil {
		return out, req, err
	}
	for _, change := range changes {
		item := change.StylePreviewRequest
		item.Value = clean(item.Value)
		req.StyleChanges = append(req.StyleChanges, item)
		out.StyleChanges = append(
			out.StyleChanges,
			MediaStyleChange{
				TargetID: s.targetID(item.Target),
				Selector: item.Target.Selector,
				Property: item.Property,
				Before:   clean(change.Previous.Value),
				After:    item.Value,
			},
		)
	}
	return out, req, nil
}
