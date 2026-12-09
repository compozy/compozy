//go:build integration && !windows

package daemon

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/extensionassets"
	"github.com/compozy/compozy/internal/store"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

func TestExtensionAssetTransport(t *testing.T) {
	t.Parallel()
	t.Run("Should serve scoped images over HTTP and UDS with browser isolation [IT-016]",
		testExtensionAssetTransport)
}

func testExtensionAssetTransport(t *testing.T) {
	t.Parallel()
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{ResolveWorkspace: true})
	workspaceA := h.WorkspaceID
	workspaceB, err := h.ResolveWorkspace(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var profileB contract.Profile
	const alternateProfile = "alternate"
	err = h.UDSJSON(t.Context(), http.MethodPost, "/api/profiles",
		contract.CreateProfileRequest{Name: alternateProfile}, &profileB)
	if err != nil {
		t.Fatal(err)
	}
	const extension = "swarm"
	scope := extensionassets.Scope{
		Home: h.HomePaths, Extension: extension, Workspace: workspaceA, Profile: store.DefaultProfileID,
	}
	full, thumb := assetRoutePNG(t, 800, 400), assetRoutePNG(t, 480, 240)
	asset, thumbnail := registerAssetRouteFixtures(t, scope, full, thumb)
	dir, err := scope.Home.ExtensionDataPath(scope.Extension, scope.Workspace, scope.Profile)
	if err != nil {
		t.Fatal(err)
	}
	const wrongTypeID = "as_0000000000000000000000000000000000000000000000000000000000000000"
	if err := os.WriteFile(filepath.Join(dir, "assets", wrongTypeID), []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	foreignWorkspace := scope
	foreignWorkspace.Workspace = workspaceB.ID
	registerAssetRouteFixtures(t, foreignWorkspace, full, thumb)
	foreignProfile := scope
	foreignProfile.Profile = profileB.ID
	registerAssetRouteFixtures(t, foreignProfile, full, thumb)
	foreignExtension := scope
	foreignExtension.Extension = "foreign"
	foreignAsset, _ := registerAssetRouteFixtures(t, foreignExtension, full, thumb)

	for _, target := range []struct {
		client *http.Client
		url    func(string) string
	}{{h.HTTPClient, h.HTTPURL}, {h.UDSClient, h.UDSURL}} {
		path := "/api/workspaces/" + workspaceA + "/extensions/" + extension + "/assets/"
		checkAssetResponse(t, target.client, target.url(path+asset), full)
		checkAssetResponse(t, target.client, target.url(path+thumbnail), thumb)
		for _, foreignPath := range []string{
			strings.Replace(path, workspaceA, workspaceB.ID, 1) + asset,
			path + asset + "?profile=" + alternateProfile,
			path + asset + "?all_profiles=true",
			path + foreignAsset,
		} {
			checkAssetError(t, target.client, target.url(foreignPath), "", http.StatusNotFound, "asset_not_found")
		}
		checkAssetError(t, target.client, target.url(path+asset), "cross-site", http.StatusForbidden, "forbidden")
		checkAssetError(t, target.client, target.url(path+wrongTypeID), "",
			http.StatusUnsupportedMediaType, "asset_type_not_allowed")
	}
}

func registerAssetRouteFixtures(t *testing.T, scope extensionassets.Scope, full, thumbnail []byte) (string, string) {
	t.Helper()
	dir, err := scope.Home.ExtensionDataPath(scope.Extension, scope.Workspace, scope.Profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"full.png": full, "thumb.png": thumbnail} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	id, thumb, err := scope.Register("full.png", "thumb.png")
	if err != nil {
		t.Fatal(err)
	}
	return id, thumb
}

func assetRoutePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func checkAssetResponse(t *testing.T, client *http.Client, url string, want []byte) {
	t.Helper()
	status, headers, body := requestAssetRoute(t, client, url, "")
	if status != http.StatusOK || !bytes.Equal(body, want) {
		t.Fatalf("%s returned %d and %d bytes, want %d image bytes", url, status, len(body), len(want))
	}
	for header, value := range map[string]string{
		"Content-Type":                 "image/png",
		"X-Content-Type-Options":       "nosniff",
		"Content-Security-Policy":      "sandbox; default-src 'none'",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Cache-Control":                "private, immutable",
	} {
		if headers.Get(header) != value {
			t.Fatalf("%s: %s = %q, want %q", url, header, headers.Get(header), value)
		}
	}
}

func checkAssetError(t *testing.T, client *http.Client, url, site string, wantStatus int, code string) {
	t.Helper()
	status, _, data := requestAssetRoute(t, client, url, site)
	if status != wantStatus || !bytes.Contains(data, []byte(code)) {
		t.Fatalf("%s responded with %d %s, want %d %s", url, status, data, wantStatus, code)
	}
}

func requestAssetRoute(t *testing.T, client *http.Client, url, site string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if site != "" {
		req.Header.Set("Sec-Fetch-Site", site)
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("could not read the asset response: %v, %v", readErr, closeErr)
	}
	return response.StatusCode, response.Header, data
}
