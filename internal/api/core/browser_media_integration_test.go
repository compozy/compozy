//go:build integration

package core_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
)

type browserMediaFixture struct{ core.BrowserService }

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
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/uploads", &buf)
		browserCheck(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		client := http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		browserCheck(t, err)
		data, err := io.ReadAll(resp.Body)
		browserCheck(t, errors.Join(err, resp.Body.Close()))
		if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"ok":true`)) {
			t.Fatalf("upload = %d %s", resp.StatusCode, data)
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
