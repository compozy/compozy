package session

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/attachments"
)

type BrowserAnnotationStyleChange struct {
	Selector string `json:"selector"`
	Property string `json:"property"`
	Before   string `json:"before"`
	After    string `json:"after"`
}
type BrowserAnnotationElementDetail struct {
	Selector  string `json:"selector"`
	TagName   string `json:"tag_name"`
	Text      string `json:"text,omitempty"`
	OuterHTML string `json:"outer_html,omitempty"`
}
type PromptBrowserAnnotation struct {
	ID            string                           `json:"id"`
	Kind          string                           `json:"kind"` // must equal "browser-annotation"
	TabID         string                           `json:"tab_id"`
	PageURL       string                           `json:"page_url"`
	PageTitle     string                           `json:"page_title"`
	Comment       string                           `json:"comment"` // <= 8000 chars
	TargetSummary string                           `json:"target_summary"`
	StyleChanges  []BrowserAnnotationStyleChange   `json:"style_changes,omitempty"` // <= 200
	Elements      []BrowserAnnotationElementDetail `json:"elements,omitempty"`      // <= 50
	RegionCount   int                              `json:"region_count,omitempty"`
	StrokeCount   int                              `json:"stroke_count,omitempty"`
	AttachmentID  string                           `json:"attachment_id,omitempty"` // validated att_<64hex>
}

// Keep annotation data separate from authored text until provider dispatch.
func encodeBrowserAnnotations(items []PromptBrowserAnnotation) (string, error) {
	if len(items) == 0 {
		return "", nil
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item.Kind != "browser-annotation" || strings.TrimSpace(item.ID) == "" || seen[item.ID] ||
			strings.TrimSpace(item.TabID) == "" || item.StrokeCount < 0 || item.RegionCount < 0 {
			return "", fmt.Errorf("%w: invalid browser annotation", ErrValidation)
		}
		seen[item.ID] = true
		if len(item.Elements) > 50 || len(item.StyleChanges) > 200 || utf8.RuneCountInString(item.Comment) > 8000 {
			return "", fmt.Errorf("%w: browser annotation exceeds the size limit", ErrValidation)
		}
		if item.AttachmentID != "" {
			if _, err := attachments.ParseAttachmentID(item.AttachmentID); err != nil {
				return "", fmt.Errorf("%w: invalid browser annotation attachment ID", ErrValidation)
			}
		}
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("session: encode browser annotations: %w", err)
	}
	return string(data), nil
}

func decodeBrowserAnnotations(raw string) ([]PromptBrowserAnnotation, error) {
	if raw == "" || raw == "[]" {
		return nil, nil
	}
	var items []PromptBrowserAnnotation
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("session: decode browser annotations: %w", err)
	}
	return items, nil
}

// The session attachment store resolves each distinct crop in the target session.
func LinkBrowserAttachments(items []PromptBrowserAnnotation, refs []AttachmentMeta) []AttachmentMeta {
	if len(items) == 0 {
		return refs
	}
	linked := make(map[string]bool)
	for _, item := range items {
		if item.AttachmentID != "" {
			linked[item.AttachmentID] = false
		}
	}
	result := make([]AttachmentMeta, 0, len(refs))
	for _, ref := range refs {
		if used, ok := linked[ref.ID]; ok {
			if used {
				continue
			}
			linked[ref.ID] = true
		}
		result = append(result, ref)
	}
	for _, item := range items {
		if id := item.AttachmentID; id != "" && !linked[id] {
			result = append(result, AttachmentMeta{ID: id, Name: "annotation.png", Kind: AttachmentKindImage, MIMEType: "image/png"})
			linked[id] = true
		}
	}
	return result
}

func projectBrowserAnnotations(message, raw string) (string, error) {
	items, err := decodeBrowserAnnotations(raw)
	if err != nil || len(items) == 0 {
		return message, err
	}
	var out strings.Builder
	out.WriteString(message)
	for _, item := range items {
		label := strings.TrimSpace(item.TargetSummary)
		if label == "" {
			label = item.PageTitle
		}
		if label == "" {
			label = item.TabID
		}
		data, err := json.Marshal(item)
		if err != nil {
			return "", fmt.Errorf("session: project browser annotation: %w", err)
		}
		if out.Len() != 0 {
			out.WriteString("\n\n")
		}
		fmt.Fprintf(&out, "[Browser annotation: %s; ref=%s]\n", annotationMarkerText(label), annotationMarkerText(item.ID))
		out.WriteString(`<compozy_context kind="browser-annotation">`)
		out.WriteString(html.EscapeString(string(data)))
		out.WriteString("</compozy_context>")
	}
	return out.String(), nil
}

func annotationMarkerText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return strings.NewReplacer("[", "&#91;", "]", "&#93;").Replace(html.EscapeString(text))
}

func validateBrowserCrops(raw string, refs []AttachmentMeta) error {
	items, err := decodeBrowserAnnotations(raw)
	if err != nil || len(items) == 0 {
		return err
	}
	images := make(map[string]bool, len(refs))
	for _, ref := range refs {
		images[ref.ID] = ref.Kind == AttachmentKindImage && ref.MIMEType == "image/png"
	}
	for _, item := range items {
		if item.AttachmentID != "" && !images[item.AttachmentID] {
			return fmt.Errorf("%w: browser annotations require PNG attachments", ErrValidation)
		}
	}
	return nil
}
