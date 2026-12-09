package extensionpkg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const assetTestWorkspace = "ws-assets"
const registerAssetMethod = "assets/register"

func TestHostAPIAssetsRegister(t *testing.T) {
	t.Parallel()
	t.Run("Should move a sniffed image to a content-hash name [UT-029]", func(t *testing.T) {
		t.Parallel()
		handler, ctx, name, dir := assetHostFixture(t)
		imageData := assetTestPNG(t)
		path := filepath.Join(dir, "image.txt")
		writeAssetFixture(t, path, imageData)
		result, err := callRegisterAsset(ctx, handler, name, assetTestWorkspace, path)
		if err != nil || !regexp.MustCompile(`^as_[a-f0-9]{64}$`).MatchString(result.Asset) {
			t.Fatalf("registered asset = %+v, %v", result, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "assets", result.Asset))
		if err != nil || !bytes.Equal(imageData, data) {
			t.Fatalf("asset file differs from input: %v", err)
		}
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("source path should be gone, got %v", err)
		}
	})
	t.Run("Should reject foreign paths, symlinks, workspace IDs and disguised text [UT-029]", func(t *testing.T) {
		t.Parallel()
		handler, ctx, name, dir := assetHostFixture(t)
		imageData := assetTestPNG(t)
		outside := filepath.Join(t.TempDir(), "outside.png")
		writeAssetFixture(t, outside, imageData)
		link := filepath.Join(dir, "linked.png")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		text := filepath.Join(dir, "text.png")
		writeAssetFixture(t, text, []byte("text"))
		valid := filepath.Join(dir, "input.png")
		writeAssetFixture(t, valid, imageData)
		for _, item := range []struct{ path, message string }{
			{outside, "outside the extension data directory"},
			{link, "outside the extension data directory"},
			{text, "PNG, JPEG, WebP or GIF"},
		} {
			if _, err := callRegisterAsset(ctx, handler, name, assetTestWorkspace, item.path); err == nil ||
				!strings.Contains(err.Error(), item.message) {
				t.Fatalf("register %s = %v, want %q", item.path, err, item.message)
			}
		}
		bound := withHostAPIInstanceKey(ctx, InstanceKey{Name: name, WorkspaceID: assetTestWorkspace})
		if _, err := callRegisterAsset(bound, handler, name, "ws-foreign", valid); err == nil ||
			!strings.Contains(err.Error(), "must match the extension scope") {
			t.Fatalf("foreign workspace result = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "assets")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("rejected registration created asset storage: %v", err)
		}
	})
}

func assetHostFixture(t *testing.T) (*HostAPIHandler, context.Context, string, string) {
	t.Helper()
	const name = "capture-fixture"
	env := newRegistryTestEnv(t)
	dir, manifest, checksum := createRegistryTestExtension(t, name, registryManifestOptions{
		permissions: []string{registerAssetMethod},
	})
	if err := env.registry.Install(manifest, dir, checksum); err != nil {
		t.Fatal(err)
	}
	paths := config.HomePaths{ExtensionDataRoot: t.TempDir()}
	workspace := &workspacepkg.ResolvedWorkspace{
		ID: assetTestWorkspace, RootDir: t.TempDir(), WorkspaceID: assetTestWorkspace,
	}
	handler := NewHostAPIHandler(nil, nil, nil,
		WithHostAPIAssets(paths, env.registry),
		WithHostAPIWorkspaceResolver(newHostAPIFakeWorkspaceResolver(workspace)),
		WithHostAPICapabilityChecker(newTestCapabilityChecker(name, SourceUser, []string{registerAssetMethod}, nil)),
	)
	dest, err := paths.ExtensionDataPath(name, assetTestWorkspace, store.DefaultProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	return handler, withHostAPIInstanceKey(t.Context(), GlobalInstanceKey(name)), name, dest
}

func callRegisterAsset(
	ctx context.Context, handler *HostAPIHandler, name, workspace, path string,
) (contract.AssetsRegisterResult, error) {
	body, err := json.Marshal(contract.AssetsRegisterParams{WorkspaceID: workspace, Path: path})
	if err != nil {
		return contract.AssetsRegisterResult{}, err
	}
	result, err := handler.Handle(ctx, name, registerAssetMethod, body)
	if err != nil {
		return contract.AssetsRegisterResult{}, err
	}
	asset, ok := result.(contract.AssetsRegisterResult)
	if !ok {
		return contract.AssetsRegisterResult{}, errors.New("unexpected asset result type")
	}
	return asset, nil
}

func assetTestPNG(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func writeAssetFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
