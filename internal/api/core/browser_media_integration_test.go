//go:build integration

package core_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
)

type browserMediaFixture struct {
	core.BrowserService
	artifactState *atomic.Int32
}

const (
	captureCached = iota + 1
	captureChanged
	captureDenied
	captureExpired
)

func (f browserMediaFixture) GetArtifact(
	_ context.Context, actor browser.Actor, id string,
) (browser.ArtifactHandle, error) {
	if actor.WorkspaceID != "ws" || (id != "bart_capture" && id != "bart_second") {
		return browser.ArtifactHandle{}, &browser.Error{Code: browser.ErrorCodePermissionDenied}
	}
	digest := "original"
	if f.artifactState != nil {
		switch f.artifactState.Load() {
		case captureCached:
			// A matching validator must skip the PNG decoder.
			return browser.ArtifactHandle{
				MIMEType: "image/png", Digest: digest, Body: io.NopCloser(strings.NewReader("unreadable")),
			}, nil
		case captureChanged:
			digest = "replacement"
		case captureDenied:
			return browser.ArtifactHandle{}, &browser.Error{Code: browser.ErrorCodePermissionDenied}
		case captureExpired:
			return browser.ArtifactHandle{}, &browser.Error{Code: browser.ErrorCodeTabNotFound}
		}
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 800, 400))); err != nil {
		return browser.ArtifactHandle{}, err
	}
	return browser.ArtifactHandle{
		MIMEType: "image/png", Digest: digest, Bytes: int64(imageData.Len()), Body: io.NopCloser(&imageData),
	}, nil
}

func (browserMediaFixture) Upload(
	_ context.Context,
	_ browser.Actor,
	tab, chooser string,
	next func() (browser.UploadFile, error),
) (browser.ActResult, error) {
	file, err := next()
	if err != nil {
		return browser.ActResult{}, err
	}
	size, err := io.Copy(io.Discard, file.Content)
	if err != nil {
		return browser.ActResult{}, err
	}
	if _, err := next(); err != io.EOF {
		return browser.ActResult{}, fmt.Errorf("unexpected multipart end: %w", err)
	}
	if size != 5<<20 || file.Name != "test.bin" || chooser != "fc_test" {
		return browser.ActResult{}, errors.New("incorrect upload")
	}
	return browser.ActResult{TabID: tab, Action: "upload", OK: true}, nil
}

func (f browserMediaFixture) UploadForDocument(
	ctx context.Context,
	actor browser.Actor,
	tab, chooser string,
	generation uint64,
	next func() (browser.UploadFile, error),
) (browser.ActResult, error) {
	// Like browser.Manager, verify the chooser and the document before reading the body.
	if generation != 7 || chooser != "fc_test" {
		return browser.ActResult{}, &browser.Error{Code: browser.ErrorCodeStaleRef}
	}
	return f.Upload(ctx, actor, tab, chooser, next)
}

func (browserMediaFixture) Download(context.Context, browser.Actor, string, string) (browser.ArtifactHandle, error) {
	return browser.ArtifactHandle{Filename: "test.html", Bytes: 4, Body: io.NopCloser(strings.NewReader("test"))}, nil
}

func (browserMediaFixture) PDF(_ context.Context, _ browser.Actor, tab, id string) (browser.PDFDocument, error) {
	var cache browser.PDFCache
	token, err := cache.Store(tab, "application/pdf", "receipt.pdf", true, strings.NewReader("%PDF-1.4"))
	if err != nil {
		return browser.PDFDocument{}, err
	}
	if id == "live" {
		return cache.Get(tab, token)
	}
	return cache.Get(tab, id)
}

func TestBrowserMediaRoutes(t *testing.T) {
	t.Run("Should resize authorized artifact images only when the HTTP request specifies a width", func(t *testing.T) {
		t.Parallel()
		url := browserHTTP(t, browserMediaFixture{}) + "/api/workspaces/ws/browser-artifacts/bart_capture"
		client := http.Client{Timeout: 5 * time.Second}
		for _, tc := range []struct {
			query string
			width int
		}{{"", 800}, {"?w=320", 320}, {"?w=480", 480}, {"?w=321", 0}, {"?w=bad", 0}} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+tc.query, nil)
			browserCheck(t, err)
			resp, err := client.Do(req)
			browserCheck(t, err)
			data, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if tc.width == 0 {
				if resp.StatusCode != http.StatusBadRequest || !bytes.Contains(data, []byte("invalid_request")) {
					t.Fatalf("%s returned %d, expected invalid_request", tc.query, resp.StatusCode)
				}
				continue
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(data))
			browserCheck(t, err)
			if resp.StatusCode != http.StatusOK || cfg.Width != tc.width || cfg.Height != tc.width/2 {
				t.Fatalf("%s returned %d with %dx%d", tc.query, resp.StatusCode, cfg.Width, cfg.Height)
			}
		}
	})
	t.Run("Should revalidate access before reusing a private thumbnail", func(t *testing.T) {
		t.Parallel()
		var state atomic.Int32
		base := browserHTTP(t, browserMediaFixture{artifactState: &state}) + "/api/workspaces/ws/browser-artifacts/"
		client := http.Client{Timeout: 5 * time.Second}
		read := func(path, validator string, status int) string {
			t.Helper()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
			browserCheck(t, err)
			if validator != "" {
				req.Header.Set("If-None-Match", validator)
			}
			resp, err := client.Do(req)
			browserCheck(t, err)
			body, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != status || (status == http.StatusNotModified && len(body) != 0) {
				t.Fatalf("%s returned %d with %d bytes", path, resp.StatusCode, len(body))
			}
			tag := resp.Header.Get("ETag")
			if status < http.StatusBadRequest && strings.Contains(path, "?w=") {
				if tag == "" || resp.Header.Get("Cache-Control") != "private, no-cache" {
					t.Fatalf("thumbnail headers = %v", resp.Header)
				}
			} else if tag != "" || status == http.StatusOK && resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected cache headers = %v", resp.Header)
			}
			return tag
		}
		const path = "bart_capture?w=320"
		tag := read(path, "", http.StatusOK)
		state.Store(captureCached)
		if read(path, `"other", `+tag, http.StatusNotModified) != tag {
			t.Fatal("A cached thumbnail changed its validator.")
		}
		read("bart_capture?w=bad", "*", http.StatusBadRequest)
		state.Store(0)
		read("bart_capture", tag, http.StatusOK)
		if read("bart_capture?w=480", tag, http.StatusOK) == tag ||
			read("bart_second?w=320", tag, http.StatusOK) == tag {
			t.Fatal("Distinct thumbnails shared a validator.")
		}
		state.Store(captureChanged)
		if read(path, tag, http.StatusOK) == tag {
			t.Fatal("The replacement retained the old validator.")
		}
		state.Store(captureDenied)
		read(path, tag, http.StatusForbidden)
		state.Store(captureExpired)
		read(path, tag, http.StatusNotFound)
	})
	t.Run("Should limit thumbnail widths and preserve small PNG dimensions", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			source int
			width  string
			want   int
		}{{800, "320", 320}, {800, "480", 480}, {240, "480", 240}, {800, "321", 0}} {
			var b bytes.Buffer
			browserCheck(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, tc.source, tc.source/2))))
			handle := browser.ArtifactHandle{
				MIMEType: "image/png",
				Body:     io.NopCloser(&b),
				Digest:   "capture",
				Bytes:    int64(b.Len()),
			}
			thumb, err := core.BrowserThumbnail(handle, tc.width)
			browserCheck(t, handle.Body.Close())
			if tc.want == 0 {
				if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeInvalidRequest}) {
					t.Fatal(err)
				}
				continue
			}
			browserCheck(t, err)
			cfg, err := png.DecodeConfig(thumb.Body)
			browserCheck(t, errors.Join(err, thumb.Body.Close()))
			if cfg.Width != tc.want || cfg.Height != tc.want/2 || !strings.Contains(thumb.Digest, tc.width) {
				t.Fatalf("thumbnail = %v, key = %s", cfg, thumb.Digest)
			}
		}
	})
	t.Run("Should reject excessive PNG dimensions before the decoder allocates pixels", func(t *testing.T) {
		t.Parallel()
		var b bytes.Buffer
		browserCheck(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))))
		// Keep the IHDR checksum valid but leave the pixel data at one pixel.
		data := b.Bytes()
		binary.BigEndian.PutUint32(data[16:20], 4097)
		binary.BigEndian.PutUint32(data[20:24], 4096)
		binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
		handle := browser.ArtifactHandle{MIMEType: "image/png", Body: io.NopCloser(&b), Bytes: int64(b.Len())}
		_, err := core.BrowserThumbnail(handle, "320")
		browserCheck(t, handle.Body.Close())
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeResultTooLarge}) {
			t.Fatal(err)
		}
	})
	t.Run("Should stream a five MiB multipart upload through the HTTP route limit", func(t *testing.T) {
		t.Parallel()
		base := browserHTTP(t, browserMediaFixture{}) + "/api/workspaces/ws/browsers/tab"
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		browserCheck(t, writer.WriteField("chooser_id", "fc_test"))
		file, err := writer.CreateFormFile("files", "test.bin")
		browserCheck(t, err)
		_, err = file.Write(make([]byte, 5<<20))
		browserCheck(t, err)
		browserCheck(t, writer.Close())
		client := http.Client{Timeout: 10 * time.Second}
		for _, tc := range []struct {
			query  string
			status int
			want   string
		}{
			{"", http.StatusOK, `"ok":true`},
			{"?document_gen=7", http.StatusOK, `"ok":true`},
			{"?document_gen=6", http.StatusConflict, "browser_stale_ref"},
			{"?document_gen=0", http.StatusBadRequest, "invalid_request"},
		} {
			req, err := http.NewRequestWithContext(
				t.Context(), http.MethodPost, base+"/uploads"+tc.query, bytes.NewReader(buf.Bytes()),
			)
			browserCheck(t, err)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			resp, err := client.Do(req)
			browserCheck(t, err)
			data, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != tc.status || !bytes.Contains(data, []byte(tc.want)) {
				t.Fatalf("upload %s = %d %s", tc.query, resp.StatusCode, data)
			}
		}
	})
	t.Run("Should sandbox verified documents and force binary download handling", func(t *testing.T) {
		t.Parallel()
		client := browserSocket(t, browserMediaFixture{})
		get := func(path string, status int, want string) http.Header {
			t.Helper()
			req, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"http://localhost/api/workspaces/ws/browsers/tab/"+path,
				nil,
			)
			browserCheck(t, err)
			resp, err := client.Do(req)
			browserCheck(t, err)
			data, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != status || !strings.Contains(string(data), want) {
				t.Fatalf("%s = %d %s", path, resp.StatusCode, data)
			}
			return resp.Header
		}
		get("pdf?doc_id=unknown", 403, "permission_denied")
		get("pdf?doc_id=live&document_gen=invalid", 400, "invalid_request")
		get("pdf?doc_id=live&document_gen=2", 409, "browser_stale_ref")
		pdf := get("pdf?doc_id=live", 200, "%PDF-")
		if pdf.Get("Content-Security-Policy") != "sandbox" || pdf.Get("Content-Type") != "application/pdf" {
			t.Fatalf("PDF headers = %v", pdf)
		}
		file := get("downloads/id", 200, "test")
		if file.Get("Content-Type") != "application/octet-stream" ||
			!strings.HasPrefix(file.Get("Content-Disposition"), "attachment") ||
			file.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("download headers = %v", file)
		}
	})
}
