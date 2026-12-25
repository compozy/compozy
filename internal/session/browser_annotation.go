package session

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/redact"
)

type BrowserAnnotationStyleChange struct {
	Selector string `json:"selector"`
	Property string `json:"property"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

type BrowserAnnotationElementDetail struct {
	Selector      string `json:"selector"`
	TagName       string `json:"tag_name"`
	Text          string `json:"text,omitempty"`
	OuterHTML     string `json:"outer_html,omitempty"`
	ComponentName string `json:"component_name,omitempty"`
	Source        string `json:"source,omitempty"`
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

const (
	maxBrowserAnnotations     = 20
	maxAnnotationElementBytes = 16 << 10
	maxAnnotationURLBytes     = 8 << 10
)

func ValidateBrowserAnnotations(items []PromptBrowserAnnotation) error {
	if len(items) > maxBrowserAnnotations {
		return fmt.Errorf(
			"%w: a prompt can contain at most %d browser annotations",
			ErrValidation,
			maxBrowserAnnotations,
		)
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item.Kind != "browser-annotation" || strings.TrimSpace(item.ID) == "" || seen[item.ID] ||
			strings.TrimSpace(item.TabID) == "" || item.StrokeCount < 0 || item.RegionCount < 0 {
			return fmt.Errorf("%w: invalid browser annotation", ErrValidation)
		}
		seen[item.ID] = true
		if len(item.Elements) > 50 || len(item.StyleChanges) > 200 || utf8.RuneCountInString(item.Comment) > 8000 {
			return fmt.Errorf("%w: browser annotation exceeds the size limit", ErrValidation)
		}
		if len(item.PageURL) > maxAnnotationURLBytes {
			return fmt.Errorf("%w: browser annotation URL exceeds %d bytes", ErrValidation, maxAnnotationURLBytes)
		}
		for _, element := range item.Elements {
			if len(element.OuterHTML) > maxAnnotationElementBytes || len(element.Text) > maxAnnotationElementBytes ||
				utf8.RuneCountInString(element.ComponentName) > 300 || utf8.RuneCountInString(element.Source) > 1000 {
				return fmt.Errorf(
					"%w: browser annotation exceeds the element limits, including %d bytes for HTML or text",
					ErrValidation,
					maxAnnotationElementBytes,
				)
			}
		}
		if item.AttachmentID != "" {
			if _, err := attachments.ParseAttachmentID(item.AttachmentID); err != nil {
				return fmt.Errorf("%w: invalid browser annotation attachment ID", ErrValidation)
			}
		}
	}
	return nil
}

// Keep annotation data separate from authored text until provider dispatch.
func encodeBrowserAnnotations(items []PromptBrowserAnnotation) (string, error) {
	if len(items) == 0 {
		return "", nil
	}
	if err := ValidateBrowserAnnotations(items); err != nil {
		return "", err
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("session: encode browser annotations: %w", err)
	}
	return string(data), nil
}

// Hash the original input before redaction so different secret values cannot replay the same receipt.
func redactBrowserAnnotations(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	safe, err := redact.DisplayJSON([]byte(raw))
	if err != nil {
		return "", fmt.Errorf("session: redact browser annotations: %w", err)
	}
	return string(safe), nil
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
			result = append(
				result,
				AttachmentMeta{ID: id, Name: "annotation.png", Kind: AttachmentKindImage, MIMEType: "image/png"},
			)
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
		for i := range item.Elements {
			item.Elements[i].OuterHTML = annotationPreview(item.Elements[i].OuterHTML)
		}
		for i := range item.StyleChanges {
			style := &item.StyleChanges[i]
			style.Before, style.After = annotationPreview(style.Before), annotationPreview(style.After)
		}
		var data strings.Builder
		encoder := json.NewEncoder(&data)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(item); err != nil {
			return "", fmt.Errorf("session: project browser annotation: %w", err)
		}
		if out.Len() != 0 {
			out.WriteString("\n\n")
		}
		fmt.Fprintf(
			&out,
			"[Browser annotation: %s; ref=%s]\n",
			annotationMarkerText(label),
			annotationMarkerText(item.ID),
		)
		out.WriteString(`<compozy_context kind="browser-annotation">`)
		out.WriteString(html.EscapeString(strings.TrimSuffix(data.String(), "\n")))
		out.WriteString("</compozy_context>")
	}
	return out.String(), nil
}

func annotationPreview(text string) string {
	const limit = 4000
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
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
