package journal

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/browser"
)

var artifactLink = regexp.MustCompile(
	`(?:https?://[^/\s"]+)?/api/workspaces/[^/\s"]+/browser-artifacts/(bart_[0-9A-Za-z]+)`,
)

type exportedEntry struct {
	Entry
	Image string `json:"image,omitempty"`
}

func escape(s string) string {
	s = html.EscapeString(s)
	return strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "`", "\\`", "\n", " ", "\r", " ").Replace(s)
}

func (s JournalStore) asset(ctx context.Context, z *zip.Writer, id, path string) (err error) {
	body, err := s.Repository.OpenPNG(ctx, s.Scope, id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, body.Close()) }()
	dst, err := z.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, body)
	return err
}

// Export follows every continuation and streams each distinct PNG once.
// The caller publishes the output only after the archive closes successfully.
func (s JournalStore) Export(
	ctx context.Context,
	profile string,
	req browser.JournalExportRequest,
	dst io.Writer,
) (err error) {
	if err := persistent(profile); err != nil {
		return err
	}
	if req.Format != "markdown-zip" && req.Format != "json-zip" {
		return invalid()
	}
	z := zip.NewWriter(dst)
	defer func() { err = errors.Join(err, z.Close()) }()
	var doc bytes.Buffer
	markdown := req.Format == "markdown-zip"
	name := "journal.json"
	if markdown {
		name = "journal.md"
		doc.WriteString("# Browser journal\n")
	} else {
		doc.WriteString("[\n")
	}
	seen := make(map[string]bool)
	first := true
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		page, err := s.List(ctx, req.JournalListRequest)
		if err != nil {
			return err
		}
		for _, e := range page.Entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			entry, err := s.exportEntry(ctx, z, e, seen)
			if err != nil {
				return err
			}
			if markdown {
				fmt.Fprintf(
					&doc,
					"\n## %s · %s\n\n%s\n\n%s\n",
					escape(e.Kind),
					escape(e.ID),
					escape(entry.Summary),
					escape(entry.URL),
				)
				if entry.Image != "" {
					fmt.Fprintf(&doc, "\n![Browser capture](%s)\n", entry.Image)
				}
			} else {
				if !first {
					doc.WriteString(",\n")
				}
				data, err := json.Marshal(entry)
				if err != nil {
					return err
				}
				doc.Write(data)
			}
			first = false
		}
		if page.NextCursor == "" {
			break
		}
		req.Cursor = page.NextCursor
	}
	if !markdown {
		doc.WriteString("\n]\n")
	}
	file, err := z.Create(name)
	if err != nil {
		return err
	}
	_, err = doc.WriteTo(file)
	return err
}

func (s JournalStore) exportEntry(
	ctx context.Context, z *zip.Writer, e Entry, seen map[string]bool,
) (exportedEntry, error) {
	entry := exportedEntry{Entry: e}
	if e.ArtifactID != "" {
		path := "assets/" + e.ArtifactID + ".png"
		if !seen[path] {
			if err := s.asset(ctx, z, e.ArtifactID, path); err != nil {
				return exportedEntry{}, err
			}
			seen[path] = true
		}
		entry.Image = path
		rewrite := func(v string) string {
			return artifactLink.ReplaceAllStringFunc(v, func(link string) string {
				if strings.HasSuffix(link, "/"+e.ArtifactID) {
					return path
				}
				return link
			})
		}
		entry.Summary = rewrite(e.Summary)
		entry.URL = rewrite(e.URL)
		if len(e.Detail) > 0 {
			entry.Detail = json.RawMessage(rewrite(string(e.Detail)))
		}
	}
	return entry, nil
}
