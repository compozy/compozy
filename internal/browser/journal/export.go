package journal

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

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

const maxJournalBytes = 64 << 20

// The document and all images share one budget before compression.
type exportWriter struct {
	ctx       context.Context
	dst       io.Writer
	remaining *int64
}

func (w exportWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(len(p)) > *w.remaining {
		return 0, &browser.Error{Code: browser.ErrorCodeResultTooLarge, Message: "Use a smaller journal time range."}
	}
	n, err := w.dst.Write(p)
	*w.remaining -= int64(n)
	return n, err
}

func writeEntry(dst io.Writer, entry exportedEntry, markdown, first bool) error {
	if markdown {
		_, err := fmt.Fprintf(
			dst,
			"\n## %s · %s\n\n%s · Tab %s (%s) · %s (%s) · Session %s · %s\n\n%s\n\n%s\n",
			escape(entry.Kind),
			escape(entry.ID),
			time.UnixMilli(entry.CreatedAt).UTC().Format(time.RFC3339Nano),
			escape(
				entry.TabID,
			),
			escape(entry.TabTitle),
			escape(string(entry.ActorKind)),
			escape(entry.ActorLabel),
			escape(entry.SessionID),
			escape(string(entry.Outcome)),
			escape(entry.Summary),
			escape(entry.URL),
		)
		if err == nil && entry.Image != "" {
			_, err = fmt.Fprintf(dst, "\n![Browser capture](%s)\n", entry.Image)
		}
		return err
	}
	if !first {
		if _, err := io.WriteString(dst, ",\n"); err != nil {
			return err
		}
	}
	return json.NewEncoder(dst).Encode(entry)
}

func (s Store) asset(ctx context.Context, z *zip.Writer, id, path string, remaining *int64) (err error) {
	body, err := s.Repository.OpenPNG(ctx, s.Scope, id)
	if err != nil {
		return browser.ArtifactOpenError(ctx, id, err)
	}
	defer func() { err = errors.Join(err, body.Close()) }()
	dst, err := z.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = io.Copy(exportWriter{ctx, dst, remaining}, body)
	return err
}

// Export follows every continuation and streams each distinct PNG once.
// The caller publishes the output only after the archive closes successfully.
func (s Store) Export(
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
	spool, err := os.CreateTemp("", "compozy-browser-journal-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, spool.Close(), os.Remove(spool.Name())) }()
	z := zip.NewWriter(dst)
	defer func() { err = errors.Join(err, z.Close(), ctx.Err()) }()
	remaining := int64(maxJournalBytes)
	doc := exportWriter{ctx, spool, &remaining}
	markdown := req.Format == "markdown-zip"
	name, header := "journal.json", "[\n"
	if markdown {
		name, header = "journal.md", "# Browser journal\n"
	}
	if _, err = io.WriteString(doc, header); err != nil {
		return err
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
			entry, err := s.exportEntry(ctx, z, e, seen, &remaining)
			if err != nil {
				return err
			}
			if err := writeEntry(doc, entry, markdown, first); err != nil {
				return err
			}
			first = false
		}
		if page.NextCursor == "" {
			break
		}
		req.Cursor = page.NextCursor
	}
	if !markdown {
		if _, err = io.WriteString(doc, "\n]\n"); err != nil {
			return err
		}
	}
	file, err := z.Create(name)
	if err != nil {
		return err
	}
	if _, err = spool.Seek(0, io.SeekStart); err != nil {
		return err
	}
	copyLimit := int64(maxJournalBytes)
	_, err = io.Copy(exportWriter{ctx, file, &copyLimit}, spool)
	return err
}

func (s Store) exportEntry(
	ctx context.Context, z *zip.Writer, e Entry, seen map[string]bool, remaining *int64,
) (exportedEntry, error) {
	entry := exportedEntry{Entry: e}
	if e.ArtifactID != "" {
		path := "assets/" + e.ArtifactID + ".png"
		if !seen[path] {
			if err := s.asset(ctx, z, e.ArtifactID, path, remaining); err != nil {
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
