package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/spec"
	"github.com/compozy/compozy/internal/codegen/sdkgo"
	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
)

func TestGenerateNativeToolCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should report only declared result classifications", func(t *testing.T) {
		t.Parallel()
		data, err := generateNativeToolCatalog()
		if err != nil {
			t.Fatal(err)
		}
		var entries []map[string]json.RawMessage
		if err := json.Unmarshal(data, &entries); err != nil {
			t.Fatal(err)
		}
		descriptors := builtintools.NativeDescriptors()
		if len(entries) != len(descriptors) {
			t.Fatalf("catalog entries = %d, want %d", len(entries), len(descriptors))
		}
		byID := make(map[toolspkg.ToolID]map[string]json.RawMessage, len(entries))
		for _, entry := range entries {
			var id toolspkg.ToolID
			if err := json.Unmarshal(entry["tool_id"], &id); err != nil {
				t.Fatal(err)
			}
			byID[id] = entry
		}
		for _, descriptor := range descriptors {
			descriptor, err := toolspkg.DescriptorWithSchemaDigests(descriptor)
			if err != nil {
				t.Fatal(err)
			}
			entry, ok := byID[descriptor.ID]
			if !ok {
				t.Fatalf("catalog omitted %s", descriptor.ID)
			}
			want := map[string]string{}
			if views := descriptor.ResultViews(); views != nil {
				want["result_contract"] = "compact_full"
				want["compact_output_schema_digest"] = views.Compact.Digest
				want["full_output_schema_digest"] = views.Full.Digest
			} else if reason, ok := builtintools.SingleResultReasonFor(descriptor.ID); ok {
				want["result_contract"] = "single"
				want["single_result_reason"] = string(reason)
			}
			for _, key := range []string{
				"result_contract", "single_result_reason", "compact_output_schema_digest", "full_output_schema_digest",
			} {
				raw, present := entry[key]
				expected, required := want[key]
				if !required {
					if present {
						t.Fatalf("%s has undeclared %s: %s", descriptor.ID, key, raw)
					}
					continue
				}
				var got string
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatal(err)
				}
				if got != expected {
					t.Fatalf("%s %s = %q, want %q", descriptor.ID, key, got, expected)
				}
			}
		}
	})
}

func TestRunWithPaths(t *testing.T) {
	t.Parallel()

	t.Run("ShouldReturnUsageWhenTargetIsMissing", func(t *testing.T) {
		t.Parallel()

		err := runWithPaths(t.Context(), nil, "ignored-openapi.json", "ignored-contracts.ts")
		if err == nil {
			t.Fatal("runWithPaths() error = nil, want usage error")
		}
		if !strings.Contains(err.Error(), "usage: compozy-codegen") {
			t.Fatalf("runWithPaths() error = %q, want usage guidance", err.Error())
		}
	})

	t.Run("ShouldRejectUnknownTargets", func(t *testing.T) {
		t.Parallel()

		err := runWithPaths(
			t.Context(),
			[]string{"unknown"},
			"ignored-openapi.json",
			"ignored-contracts.ts",
		)
		if err == nil {
			t.Fatal("runWithPaths() error = nil, want unknown target error")
		}
		if !strings.Contains(err.Error(), `unknown codegen target "unknown"`) {
			t.Fatalf("runWithPaths() error = %q, want unknown target guidance", err.Error())
		}
	})

	t.Run("ShouldWriteAndCheckOpenAPIAtProvidedPath", func(t *testing.T) {
		t.Parallel()

		openapiPath := filepath.Join(t.TempDir(), "generated", "compozy.json")

		if err := runWithPaths(
			t.Context(),
			[]string{"openapi"},
			openapiPath,
			"ignored-contracts.ts",
		); err != nil {
			t.Fatalf("runWithPaths(openapi) error = %v", err)
		}

		content, err := os.ReadFile(openapiPath)
		if err != nil {
			t.Fatalf("os.ReadFile(%q) error = %v", openapiPath, err)
		}
		if !bytes.Contains(content, []byte(`"openapi": "3.0.3"`)) {
			t.Fatalf("generated openapi missing version header: %s", string(content))
		}

		if err := runWithPaths(
			t.Context(),
			[]string{"check"},
			openapiPath,
			filepath.Join(t.TempDir(), "missing.ts"),
		); err == nil {
			t.Fatal("runWithPaths(check) error = nil, want sdk missing output error")
		} else if !strings.Contains(
			err.Error(),
			"missing; run codegen",
		) {
			t.Fatalf("runWithPaths(check) error = %q, want missing output guidance", err.Error())
		}

		if err := checkOpenAPI(openapiPath); err != nil {
			t.Fatalf("checkOpenAPI() error = %v", err)
		}
	})

	t.Run("ShouldWriteAndCheckSDKContractsAtProvidedPath", func(t *testing.T) {
		t.Parallel()

		sdkContractsPath := filepath.Join(t.TempDir(), "sdk", "contracts.ts")

		if err := runWithPaths(
			t.Context(),
			[]string{"sdk-contracts"},
			"ignored-openapi.json",
			sdkContractsPath,
		); err != nil {
			t.Fatalf("runWithPaths(sdk-contracts) error = %v", err)
		}

		content, err := os.ReadFile(sdkContractsPath)
		if err != nil {
			t.Fatalf("os.ReadFile(%q) error = %v", sdkContractsPath, err)
		}
		if !bytes.Contains(content, []byte("Code generated by go run ./cmd/compozy-codegen sdk-contracts")) {
			t.Fatalf("generated sdk contracts missing header: %s", string(content))
		}

		if err := checkSDKContracts(t.Context(), sdkContractsPath); err != nil {
			t.Fatalf("checkSDKContracts() error = %v", err)
		}
	})

	t.Run("Should write all and reject stale artifacts", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		openapiPath := filepath.Join(dir, "openapi", "compozy.json")
		sdkContractsPath := filepath.Join(dir, "sdk", "typescript", "src", "generated", "contracts.ts")

		if err := runWithPaths(
			t.Context(),
			[]string{subcommandAll},
			openapiPath,
			sdkContractsPath,
		); err != nil {
			t.Fatalf("runWithPaths(all) error = %v", err)
		}
		if err := runWithPaths(t.Context(), []string{"check"}, openapiPath, sdkContractsPath); err != nil {
			t.Fatalf("runWithPaths(check) error = %v", err)
		}

		typescriptPath := filepath.Join(sdkTypeScriptPathFor(openapiPath), "sdk", "sdk.gen.ts")
		originalTypeScript, err := os.ReadFile(typescriptPath)
		if err != nil {
			t.Fatalf("read TypeScript SDK: %v", err)
		}
		if err := os.WriteFile(typescriptPath, []byte("export const stale = true;\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		err = runWithPaths(t.Context(), []string{"check"}, openapiPath, sdkContractsPath)
		if !errors.Is(err, ErrStaleGeneratedFile) {
			t.Fatalf("global check error = %v, want stale TypeScript SDK", err)
		}
		if err := os.WriteFile(typescriptPath, originalTypeScript, 0o600); err != nil {
			t.Fatal(err)
		}

		originalOpenAPI, err := os.ReadFile(openapiPath)
		if err != nil {
			t.Fatalf("read original OpenAPI: %v", err)
		}
		originalSDK, err := os.ReadFile(sdkContractsPath)
		if err != nil {
			t.Fatalf("read original SDK contracts: %v", err)
		}

		if err := os.WriteFile(openapiPath, []byte("{\"broken\":true}\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", openapiPath, err)
		}
		err = runWithPaths(t.Context(), []string{"check"}, openapiPath, sdkContractsPath)
		if !errors.Is(err, ErrStaleGeneratedFile) {
			t.Fatalf("runWithPaths(check) error = %v, want ErrStaleGeneratedFile for stale openapi", err)
		}

		if err := os.WriteFile(openapiPath, originalOpenAPI, 0o644); err != nil {
			t.Fatalf("restore OpenAPI fixture: %v", err)
		}
		if err := os.WriteFile(sdkContractsPath, []byte("export type Broken = true;\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", sdkContractsPath, err)
		}
		err = runWithPaths(t.Context(), []string{"check"}, openapiPath, sdkContractsPath)
		if !errors.Is(err, ErrStaleGeneratedFile) {
			t.Fatalf("runWithPaths(check) error = %v, want ErrStaleGeneratedFile for stale sdk", err)
		}

		if err := os.WriteFile(sdkContractsPath, originalSDK, 0o644); err != nil {
			t.Fatalf("restore SDK fixture: %v", err)
		}
		loopEnumsPath := loopEnumsPathFor(openapiPath)
		if err := os.WriteFile(loopEnumsPath, []byte("export const Broken = true;\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", loopEnumsPath, err)
		}
		err = runWithPaths(t.Context(), []string{"check"}, openapiPath, sdkContractsPath)
		if !errors.Is(err, ErrStaleGeneratedFile) {
			t.Fatalf("runWithPaths(check) error = %v, want ErrStaleGeneratedFile for stale loop enums", err)
		}
	})

	t.Run("Should reject a stale generated Go contract through the global check", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		openapiPath := filepath.Join(dir, "openapi", "compozy.json")
		sdkContractsPath := filepath.Join(dir, "sdk", "typescript", "contracts.ts")
		sdkGoContractsPath := filepath.Join(dir, "sdk", "go", "contracts")
		if err := runWithAllPaths(
			t.Context(),
			[]string{subcommandAll},
			openapiPath,
			sdkContractsPath,
			sdkGoContractsPath,
		); err != nil {
			t.Fatalf("runWithAllPaths(all) error = %v", err)
		}

		generated, err := sdkgo.Generate()
		if err != nil {
			t.Fatalf("sdkgo.Generate() error = %v", err)
		}
		name := generated.FileNames()[0]
		path := filepath.Join(sdkGoContractsPath, name)
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("os.ReadFile(%q) error = %v", path, err)
		}
		if len(content) == 0 {
			t.Fatalf("generated contract %q is empty", path)
		}
		content[len(content)-1] ^= 1
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", path, err)
		}

		err = runWithAllPaths(
			t.Context(),
			[]string{"check"},
			openapiPath,
			sdkContractsPath,
			sdkGoContractsPath,
		)
		if !errors.Is(err, ErrStaleGeneratedFile) || !strings.Contains(err.Error(), name) {
			t.Fatalf("runWithAllPaths(check) error = %v, want stale %s", err, name)
		}
	})
}

func TestRun(t *testing.T) {
	t.Run("ShouldReturnUsageWhenTargetIsMissing", func(t *testing.T) {
		t.Parallel()

		err := run(t.Context(), nil)
		if err == nil {
			t.Fatal("run() error = nil, want usage error")
		}
		if !strings.Contains(err.Error(), "usage: compozy-codegen") {
			t.Fatalf("run() error = %q, want usage guidance", err.Error())
		}
	})

	t.Run("ShouldRejectUnknownTargets", func(t *testing.T) {
		t.Parallel()

		err := run(t.Context(), []string{"unknown"})
		if err == nil {
			t.Fatal("run() error = nil, want unknown target error")
		}
		if !strings.Contains(err.Error(), `unknown codegen target "unknown"`) {
			t.Fatalf("run() error = %q, want unknown target guidance", err.Error())
		}
	})
}

func TestCheckJSONFile(t *testing.T) {
	tests := []struct {
		name        string
		fileContent []byte
		want        []byte
		wantErr     error
	}{
		{
			name:        "ShouldIgnoreFormattingDifferences",
			fileContent: []byte("{\n  \"z\": 1,\n  \"nested\": {\"b\": 2, \"a\": [1, 2]}\n}\n"),
			want:        []byte("{\"nested\":{\"a\":[1,2],\"b\":2},\"z\":1}"),
		},
		{
			name:        "ShouldRejectContentDifferences",
			fileContent: []byte("{\"version\":1}\n"),
			want:        []byte("{\"version\":2}\n"),
			wantErr:     ErrStaleGeneratedFile,
		},
		{
			name:        "ShouldIgnoreEquivalentNumberRepresentations",
			fileContent: []byte("{\"version\":1.0}\n"),
			want:        []byte("{\"version\":1}\n"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "openapi.json")
			if err := os.WriteFile(path, tt.fileContent, 0o644); err != nil {
				t.Fatalf("os.WriteFile() error = %v", err)
			}

			err := checkJSONFile(path, tt.want)
			switch {
			case tt.wantErr == nil && err != nil:
				t.Fatalf("checkJSONFile() error = %v, want nil", err)
			case tt.wantErr != nil && !errors.Is(err, tt.wantErr):
				t.Fatalf("checkJSONFile() error = %v, want %v", err, tt.wantErr)
			}
		})
	}

	t.Run("ShouldReportMissingFiles", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "missing-openapi.json")
		err := checkJSONFile(path, []byte("{}"))
		if err == nil {
			t.Fatal("checkJSONFile() error = nil, want missing file error")
		}
		if !strings.Contains(err.Error(), "missing; run codegen") {
			t.Fatalf("checkJSONFile() error = %q, want missing output guidance", err.Error())
		}
	})

	t.Run("ShouldRejectInvalidCheckedInJSON", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "openapi.json")
		if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		err := checkJSONFile(path, []byte("{}"))
		if err == nil {
			t.Fatal("checkJSONFile() error = nil, want decode error")
		}
		if !strings.Contains(err.Error(), "decode") {
			t.Fatalf("checkJSONFile() error = %q, want decode context", err.Error())
		}
	})

	t.Run("ShouldRejectInvalidGeneratedJSON", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "openapi.json")
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		err := checkJSONFile(path, []byte("{broken"))
		if err == nil {
			t.Fatal("checkJSONFile() error = nil, want decode error")
		}
		if !strings.Contains(err.Error(), "decode generated json") {
			t.Fatalf("checkJSONFile() error = %q, want generated decode context", err.Error())
		}
	})
}

func TestCheckFile(t *testing.T) {
	t.Run("ShouldAcceptMatchingContent", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "generated.ts")
		want := []byte("export type Value = \"ready\";\n")
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		if err := checkFile(path, want); err != nil {
			t.Fatalf("checkFile() error = %v", err)
		}
	})

	t.Run("ShouldRejectStaleContent", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "generated.ts")
		if err := os.WriteFile(path, []byte("export type Value = \"stale\";\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		err := checkFile(path, []byte("export type Value = \"fresh\";\n"))
		if !errors.Is(err, ErrStaleGeneratedFile) {
			t.Fatalf("checkFile() error = %v, want ErrStaleGeneratedFile", err)
		}
	})

	t.Run("ShouldReportMissingContent", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "missing.ts")
		err := checkFile(path, []byte("export type Value = \"fresh\";\n"))
		if err == nil {
			t.Fatal("checkFile() error = nil, want missing file error")
		}
		if !strings.Contains(err.Error(), "missing; run codegen") {
			t.Fatalf("checkFile() error = %q, want missing output guidance", err.Error())
		}
	})
}

func TestCanonicalJSON(t *testing.T) {
	t.Run("ShouldNormalizeValidJSON", func(t *testing.T) {
		t.Parallel()

		got, err := canonicalJSON([]byte("{\"z\":1,\"nested\":{\"b\":2,\"a\":1}}"))
		if err != nil {
			t.Fatalf("canonicalJSON() error = %v", err)
		}
		if string(got) != "{\"nested\":{\"a\":1,\"b\":2},\"z\":1}" {
			t.Fatalf("canonicalJSON() = %q, want canonical ordering", string(got))
		}
	})

	t.Run("ShouldRejectInvalidJSON", func(t *testing.T) {
		t.Parallel()

		if _, err := canonicalJSON([]byte("{broken")); err == nil {
			t.Fatal("canonicalJSON() error = nil, want invalid json error")
		}
	})
}

func TestWriteOpenAPI(t *testing.T) {
	t.Parallel()

	t.Run("Should propagate write errors", func(t *testing.T) {
		t.Parallel()

		err := writeOpenAPI(t.Context(), t.TempDir())
		if err == nil {
			t.Fatal("writeOpenAPI() error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), "write openapi") {
			t.Fatalf("writeOpenAPI() error = %q, want wrapped write context", err.Error())
		}
	})
}

func TestWriteSDKContracts(t *testing.T) {
	t.Parallel()

	t.Run("Should propagate write errors", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("directory permission semantics differ on windows")
		}

		dir := filepath.Join(t.TempDir(), "locked")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", dir, err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatalf("os.Chmod(%q) error = %v", dir, err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatalf("restore directory permissions: %v", err)
			}
		})

		err := writeSDKContracts(t.Context(), filepath.Join(dir, "contracts.ts"))
		if err == nil {
			t.Fatal("writeSDKContracts() error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), "write sdk contracts") {
			t.Fatalf("writeSDKContracts() error = %q, want wrapped write context", err.Error())
		}
	})
}

func TestWriteAll(t *testing.T) {
	t.Parallel()

	t.Run("Should reject generated tree symlinks before publishing artifacts", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		document := filepath.Join(dir, "openapi.json")
		outside := filepath.Join(dir, "outside.go")
		contracts := filepath.Join(dir, "contracts")
		originals := map[string][]byte{
			document: []byte("old-document\n"),
			outside:  []byte("outside-content\n"),
		}
		for path, content := range originals {
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Mkdir(contracts, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(contracts, "types.go")); err != nil {
			t.Fatal(err)
		}
		err := publishAllGeneratedArtifacts(allGeneratedArtifacts{
			files:   []generatedArtifact{{path: document, content: []byte("new-document\n")}},
			goFiles: map[string][]byte{"types.go": []byte("new-contracts\n")},
		}, contracts, publishGeneratedFile, publishGeneratedTree)
		if err == nil || !strings.Contains(err.Error(), "must be regular") {
			t.Fatalf("publication error = %v, want rejected generated symlink", err)
		}
		assertGeneratedArtifactsEqual(t, originals)
	})

	t.Run("Should restore generated Go files without touching handwritten client code on failure", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		contracts := filepath.Join(dir, "contracts")
		client := filepath.Join(dir, "client")
		oldContracts := map[string][]byte{"types.go": []byte("package contracts\n")}
		oldClient := map[string][]byte{
			"client.go":  []byte("package client\n"),
			"old_gen.go": []byte("package client\n"),
		}
		for path, files := range map[string]map[string][]byte{contracts: oldContracts, client: oldClient} {
			if err := publishGeneratedTree(path, files); err != nil {
				t.Fatal(err)
			}
		}
		publicationErr := errors.New("client publication failed")
		err := publishAllGeneratedArtifacts(allGeneratedArtifacts{
			goFiles:    map[string][]byte{"new.go": []byte("package contracts\n")},
			clientPath: client, clientFiles: map[string][]byte{"new_gen.go": []byte("package client\n")},
		}, contracts, func(path string, content []byte) error {
			if err := publishGeneratedFile(path, content); err != nil {
				return err
			}
			if path == filepath.Join(client, "new_gen.go") {
				return publicationErr
			}
			return nil
		}, publishGeneratedTree)
		if !errors.Is(err, publicationErr) {
			t.Fatalf("publication error = %v", err)
		}
		assertGeneratedTreeEqual(t, contracts, oldContracts)
		assertGeneratedTreeEqual(t, client, oldClient)
	})

	t.Run(
		"Should preserve handwritten edits when rolling back TypeScript",
		func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			document := filepath.Join(dir, "openapi.json")
			contracts := filepath.Join(dir, "contracts")
			client := filepath.Join(dir, "go-client")
			typescript := filepath.Join(dir, "typescript-client")
			oldDocument := []byte("old-document\n")
			oldContracts := map[string][]byte{"types.go": []byte("old-contracts\n")}
			oldClient := map[string][]byte{"client.go": []byte("handwritten\n"), "old_gen.go": []byte("old-client\n")}
			oldTypeScript := map[string][]byte{
				"sdk/sdk.gen.ts":               []byte("old-resources\n"),
				"sse/core/client.gen.ts":       []byte("old-stream-runtime\n"),
				"openapi/compozy-openapi.d.ts": []byte("old-types\n"),
			}
			if err := os.WriteFile(document, oldDocument, 0o600); err != nil {
				t.Fatal(err)
			}
			for path, files := range map[string]map[string][]byte{contracts: oldContracts, client: oldClient, typescript: oldTypeScript} {
				if err := publishGeneratedTree(path, files); err != nil {
					t.Fatal(err)
				}
			}
			handwritten := filepath.Join(client, "client.go")
			if err := os.Chmod(handwritten, 0o644); err != nil {
				t.Fatal(err)
			}
			concurrentEdit := []byte("concurrent handwritten edit\n")

			publicationErr := errors.New("TypeScript publication failed")
			err := publishAllGeneratedArtifacts(allGeneratedArtifacts{
				files:           []generatedArtifact{{path: document, content: []byte("new-document\n")}},
				goFiles:         map[string][]byte{"new.go": []byte("new-contracts\n")},
				clientPath:      client,
				clientFiles:     map[string][]byte{"new_gen.go": []byte("new-client\n")},
				typescriptPath:  typescript,
				typescriptFiles: map[string][]byte{"sdk/new.gen.ts": []byte("new-resources\n")},
			}, contracts, publishGeneratedFile, func(path string, files map[string][]byte) error {
				if err := publishGeneratedTree(path, files); err != nil {
					return err
				}
				if path == typescript {
					if err := os.WriteFile(handwritten, concurrentEdit, 0o644); err != nil {
						return err
					}
					return publicationErr
				}
				return nil
			})
			if !errors.Is(err, publicationErr) {
				t.Fatalf("publication error = %v", err)
			}
			oldClient["client.go"] = concurrentEdit
			info, err := os.Stat(handwritten)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o644 {
				t.Fatalf("handwritten mode = %o, want 644", info.Mode().Perm())
			}

			assertGeneratedArtifactsEqual(t, map[string][]byte{document: oldDocument})
			assertGeneratedTreeEqual(t, contracts, oldContracts)
			assertGeneratedTreeEqual(t, client, oldClient)
			assertGeneratedTreeEqual(t, typescript, oldTypeScript)
		},
	)

	t.Run("Should restore every file when file publication fails", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		first := filepath.Join(dir, "first.json")
		second := filepath.Join(dir, "second.ts")
		originals := map[string][]byte{first: []byte("first-old\n"), second: []byte("second-old\n")}
		for path, content := range originals {
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatalf("os.WriteFile(%q) error = %v", path, err)
			}
		}
		publishErr := errors.New("injected file publication failure")
		treeCalled := false
		err := publishAllGeneratedArtifacts(allGeneratedArtifacts{files: []generatedArtifact{
			{path: first, content: []byte("first-new\n")},
			{path: second, content: []byte("second-new\n")},
		}}, filepath.Join(dir, "go-contracts"), func(path string, content []byte) error {
			if path == second {
				return publishErr
			}
			return publishGeneratedFile(path, content)
		}, func(string, map[string][]byte) error {
			treeCalled = true
			return nil
		})
		if !errors.Is(err, publishErr) || treeCalled {
			t.Fatalf("publishAllGeneratedArtifacts() error/tree = %v/%t, want %v/false", err, treeCalled, publishErr)
		}
		assertGeneratedArtifactsEqual(t, originals)
	})

	t.Run("Should restore every file when Go tree publication fails", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "artifact.json")
		goTree := filepath.Join(dir, "go-contracts")
		originals := map[string][]byte{path: []byte("old\n")}
		if err := os.WriteFile(path, originals[path], 0o600); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", path, err)
		}
		if err := os.MkdirAll(goTree, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", goTree, err)
		}
		originalTree := map[string][]byte{
			"keep.go":   []byte("package contracts\n"),
			"remove.go": []byte("package contracts\n\nconst Removed = true\n"),
		}
		for name, content := range originalTree {
			if err := os.WriteFile(filepath.Join(goTree, name), content, 0o600); err != nil {
				t.Fatalf("os.WriteFile(%q) error = %v", name, err)
			}
		}
		treeErr := errors.New("injected Go tree publication failure")
		err := publishAllGeneratedArtifacts(allGeneratedArtifacts{
			files:   []generatedArtifact{{path: path, content: []byte("new\n")}},
			goFiles: map[string][]byte{"types.go": []byte("package contracts\n")},
		}, goTree, publishGeneratedFile, func(treePath string, _ map[string][]byte) error {
			if err := os.WriteFile(filepath.Join(treePath, "keep.go"), []byte("mutated\n"), 0o600); err != nil {
				return err
			}
			if err := os.Remove(filepath.Join(treePath, "remove.go")); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(treePath, "new.go"), []byte("new\n"), 0o600); err != nil {
				return err
			}
			return treeErr
		})
		if !errors.Is(err, treeErr) {
			t.Fatalf("publishAllGeneratedArtifacts() error = %v, want %v", err, treeErr)
		}
		assertGeneratedArtifactsEqual(t, originals)
		assertGeneratedTreeEqual(t, goTree, originalTree)
	})
}

func TestAppSDKArtifacts(t *testing.T) {
	t.Parallel()
	t.Run("Should cover every registry operation with its SDK transport resource and app decision", func(t *testing.T) {
		t.Parallel()
		content, err := generateSDKSamples()
		if err != nil {
			t.Fatal(err)
		}
		var manifest sdkSampleManifest
		if err := json.Unmarshal(content, &manifest); err != nil {
			t.Fatal(err)
		}
		operations := spec.Operations()
		if manifest.Version != 1 || len(manifest.Operations) != len(operations) {
			t.Fatalf(
				"manifest version/count = %d/%d, registry count %d",
				manifest.Version,
				len(manifest.Operations),
				len(operations),
			)
		}
		for _, operation := range operations {
			sample, exists := manifest.Operations[operation.OperationID]
			if !exists || sample.AppAccess != operation.AppAccess || sample.Kind != sdkOperationKind(operation) {
				t.Fatalf("sample %s disagrees with registry: %#v", operation.OperationID, sample)
			}
			if sample.Resource == "" || sample.Resource != sdkResourceName(operation) {
				t.Fatalf("sample %s resource disagrees with registry: %q", operation.OperationID, sample.Resource)
			}
			if sample.Kind == "websocket" {
				continue
			}
			if !strings.Contains(sample.Go, "client.New(ctx") {
				t.Fatalf("sample %s omits a Go SDK call", operation.OperationID)
			}
			if slices.Contains(operation.Transports, spec.TransportHTTP) {
				if !strings.Contains(sample.TypeScript, "Compozy.connect()") {
					t.Fatalf("sample %s omits a TypeScript SDK call", operation.OperationID)
				}
			} else if sample.TypeScript != "" {
				t.Fatalf("sample %s advertises an HTTP SDK call for a UDS-only operation", operation.OperationID)
			}
		}
		for id, snippets := range map[string][]string{
			"getSessionChangePatches": {`"path": ["path"]`, `Path: []string{"path"}`},
			"listOpenAIModels":        {`client.New(ctx, client.WithBaseURL("http://127.0.0.1:2123"))`},
			"listProviders":           {"client.New(ctx)"},
			"listLoopExecutionsAggregate": {
				"compozy.loops.listLoopExecutionsAggregate({ query",
				"c.ListLoopExecutionsAggregate(ctx",
			},
			"sendSessionPrompt":       {"compozy.prompt(", "c.Prompt("},
			"streamSession":           {"compozy.events(\"streamSession\"", "Next()"},
			"createSession":           {"client.CreateSessionRequest{ /* request fields */ }"},
			"resolveWorkspace":        {"client.ResolveWorkspaceRequest{ /* request fields */ }"},
			"uploadSessionAttachment": {"&client.UploadFile{ /* name, content type, reader */ }"},
		} {
			for _, snippet := range snippets {
				sample := manifest.Operations[id]
				if !strings.Contains(sample.TypeScript+sample.Go, snippet) {
					t.Fatalf("sample %s missing %q", id, snippet)
				}
			}
		}
		for id, resource := range map[string]string{
			"listLoopExecutionsAggregate": "loops", "createAppToken": "appTokens", "sendSessionPrompt": "sessions",
			"streamSession": "sessions", "streamWindowManager": "workspaces",
		} {
			if got := manifest.Operations[id].Resource; got != resource {
				t.Fatalf("sample %s resource = %q, want %q", id, got, resource)
			}
		}
	})
	t.Run("Should type check every Go example against the public client signatures", func(t *testing.T) {
		t.Parallel()
		generated, err := generateSDKClient()
		if err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir("../../sdk/go/client")
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_gen.go") ||
				strings.HasSuffix(name, "_test.go") {
				continue
			}
			content, err := os.ReadFile(filepath.Join("..", "..", "sdk", "go", "client", name))
			if err != nil {
				t.Fatal(err)
			}
			generated.Files[name] = content
		}
		fset := token.NewFileSet()
		files := make([]*ast.File, 0, len(generated.Files)+1)
		for name, content := range generated.Files {
			file, err := parser.ParseFile(fset, name, content, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, declaration := range file.Decls {
				if function, ok := declaration.(*ast.FuncDecl); ok {
					function.Body = &ast.BlockStmt{List: []ast.Stmt{
						&ast.ExprStmt{
							X: &ast.CallExpr{Fun: ast.NewIdent("panic"), Args: []ast.Expr{ast.NewIdent("nil")}},
						},
					}}
				}
			}
			files = append(files, file)
		}
		content, err := generateSDKSamples()
		if err != nil {
			t.Fatal(err)
		}
		var manifest sdkSampleManifest
		if err := json.Unmarshal(content, &manifest); err != nil {
			t.Fatal(err)
		}
		var source strings.Builder
		source.WriteString("package client\nimport (\"context\"; \"fmt\"; \"errors\"; \"io\"; \"encoding/json\")\n")
		source.WriteString("var _ = ReviewSpec{Decisions: []ReviewDecision{\"approve\"}}\n")
		source.WriteString(`
var _ json.Marshaler = PromptOriginMeta{Kind: "extension", Provenance: "extension:swarm"}
var _ = SessionInputPayload{Origin: &PromptOriginMeta{
 Kind: "session", SessionID: "peer", WorkspaceID: "workspace", Hop: 1, NotifyOnComplete: true,
}}
`)
		for id, sample := range manifest.Operations {
			if sample.Go != "" {
				fmt.Fprintf(
					&source,
					"func sample_%s(ctx context.Context) error {\n%s\nreturn nil\n}\n",
					id,
					strings.ReplaceAll(sample.Go, "client.", ""),
				)
			}
		}
		file, err := parser.ParseFile(fset, "sdk_samples.go", source.String(), 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
		config := types.Config{Importer: importer.Default(), DisableUnusedImportCheck: true}
		if _, err := config.Check("sdk/client", fset, files, nil); err != nil {
			t.Fatalf("Go SDK samples do not compile against client signatures: %v", err)
		}
	})
	t.Run("Should construct struct bodies conventionally while preserving other request types", func(t *testing.T) {
		t.Parallel()
		declarations := `package client
import "encoding/json"
type Client struct{}
type Request struct{ Message string }
type RequestAlias = Request
type DefinedRequest Request
type NamedText string
type NamedMap map[string]any
type RawAlias = json.RawMessage
type UploadFile struct{ Name, ContentType string }
`
		source := `package client
import "encoding/json"
func (c *Client) Struct(body Request) {}
func (c *Client) Alias(body RequestAlias) {}
func (c *Client) Defined(body DefinedRequest) {}
func (c *Client) Map(body map[string]any) {}
func (c *Client) NamedMap(body NamedMap) {}
func (c *Client) Text(body string) {}
func (c *Client) NamedText(body NamedText) {}
func (c *Client) Count(body int64) {}
func (c *Client) Toggle(body bool) {}
func (c *Client) Raw(body json.RawMessage) {}
func (c *Client) RawAlias(body RawAlias) {}
func (c *Client) Pointer(body *Request) {}
func (c *Client) TextPointer(body *string) {}
func (c *Client) MapPointer(body *map[string]any) {}
func (c *Client) DoublePointer(body **Request) {}
func (c *Client) Upload(body *UploadFile) {}
`
		expressions, err := sdkGoRequestExpressions(map[string][]byte{
			"types.go": []byte(declarations), "requests.go": []byte(source),
		})
		if err != nil {
			t.Fatal(err)
		}
		for method, expected := range map[string]string{
			"Struct": "Request", "Alias": "RequestAlias", "Defined": "DefinedRequest",
			"Map": "map[string]any", "Text": "string", "Count": "int64", "Toggle": "bool",
			"Raw": "json.RawMessage", "Pointer": "*Request", "Upload": "*UploadFile",
			"NamedMap": "NamedMap", "NamedText": "NamedText", "RawAlias": "RawAlias",
			"TextPointer": "*string", "MapPointer": "*map[string]any", "DoublePointer": "**Request",
		} {
			expression, exists := expressions[method]
			if !exists {
				t.Fatalf("request expression missing for %s", method)
			}
			source += fmt.Sprintf("var _ %s = %s\n", expected, strings.ReplaceAll(expression, "client.", ""))
		}
		for method, expected := range map[string]string{
			"Struct":   "client.Request{ /* request fields */ }",
			"RawAlias": `client.RawAlias("{}")`,
			"Alias":    "client.RequestAlias{ /* request fields */ }",
			"Defined":  "client.DefinedRequest{ /* request fields */ }",
			"Pointer":  "&client.Request{ /* request fields */ }",
			"Upload":   "&client.UploadFile{ /* name, content type, reader */ }",
		} {
			if got := expressions[method]; got != expected {
				t.Fatalf("%s body expression = %q, want %q", method, got, expected)
			}
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "requests.go", source, 0)
		if err != nil {
			t.Fatal(err)
		}
		typesFile, err := parser.ParseFile(fset, "types.go", declarations, 0)
		if err != nil {
			t.Fatal(err)
		}
		config := types.Config{Importer: importer.Default()}
		if _, err := config.Check("sdk/client", fset, []*ast.File{file, typesFile}, nil); err != nil {
			t.Fatalf("request expressions do not match method signatures: %v", err)
		}
	})
	t.Run("Should identify the operation whose sample is stale", func(t *testing.T) {
		t.Parallel()
		content, err := generateSDKSamples()
		if err != nil {
			t.Fatal(err)
		}
		var manifest sdkSampleManifest
		if err := json.Unmarshal(content, &manifest); err != nil {
			t.Fatal(err)
		}
		sample := manifest.Operations["cancelLoopRun"]
		sample.Go = strings.ReplaceAll(sample.Go, "map[string]any", "client.NonexistentRequest")
		manifest.Operations["cancelLoopRun"] = sample
		stale, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "sdk-samples.json")
		if err := os.WriteFile(path, stale, 0o600); err != nil {
			t.Fatal(err)
		}
		err = checkSDKSampleManifest(path, content)
		if !errors.Is(err, ErrStaleGeneratedFile) || !strings.Contains(err.Error(), "cancelLoopRun") {
			t.Fatalf("stale sample error = %v, want cancelLoopRun and stale identity", err)
		}
	})

	t.Run("Should retain distinct successful response variants and encode array query parameters", func(t *testing.T) {
		t.Parallel()
		operations, err := sdkClientOperations(spec.Operations())
		if err != nil {
			t.Fatal(err)
		}
		foundUnion, foundApproval, foundArray := false, false, false
		for _, operation := range operations {
			if operation.ID == "sendSessionPrompt" || operation.ID == "streamWindowManager" {
				t.Fatalf("unsupported generated method %s", operation.ID)
			}
			if operation.ID == "streamSessionCatalog" {
				foundUnion = true
				// Preserve the existing catalog decoders while adding the session-independent notice.
				wantVariants := []any{
					contract.SessionCatalogEventPayload{},
					contract.SessionAttentionEventPayload{},
					contract.OperatorNotificationEventPayload{},
					contract.AgentInstancePayload{},
					contract.MCPAuthGrantRejectedEventPayload{},
				}
				if operation.Kind != sdkgo.ClientOperationSSE ||
					!reflect.DeepEqual(operation.ResponseVariants, wantVariants) {
					t.Fatalf("catalog variants = %#v, want %#v", operation.ResponseVariants, wantVariants)
				}
			}
			if operation.ID == "invokeTool" {
				foundApproval = true
				if len(operation.ResponseVariants) != 2 {
					t.Fatalf("tool completion/approval variants = %#v", operation)
				}
			}
			if operation.ID == "getWorktreeExitPlan" {
				for _, param := range operation.Params {
					if param.Name == "include" {
						foundArray = param.GoType == "[]string"
					}
				}
			}
		}
		if !foundUnion || !foundApproval || !foundArray {
			t.Fatalf("stream/approval/array coverage = %t/%t/%t", foundUnion, foundApproval, foundArray)
		}
	})
}

func assertGeneratedArtifactsEqual(t *testing.T, expected map[string][]byte) {
	t.Helper()
	for path, want := range expected {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("os.ReadFile(%q) error = %v", path, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("artifact %q after rollback = %q, want %q", path, got, want)
		}
	}
}

func assertGeneratedTreeEqual(t *testing.T, path string, expected map[string][]byte) {
	t.Helper()
	actual := make(map[string][]byte)
	err := filepath.WalkDir(path, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name, err := filepath.Rel(path, file)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		actual[filepath.ToSlash(name)] = content
		return nil
	})
	if err != nil {
		t.Fatalf("read generated tree %q: %v", path, err)
	}
	if len(actual) != len(expected) {
		t.Fatalf("generated tree files = %d, want %d", len(actual), len(expected))
	}
	for name, want := range expected {
		got, exists := actual[name]
		if !exists || !bytes.Equal(got, want) {
			t.Fatalf("generated tree file %q = %q, want %q", name, got, want)
		}
	}
}

func TestShutdownSignals(t *testing.T) {
	t.Parallel()

	signals := shutdownSignals()
	if !slices.ContainsFunc(signals, func(signal os.Signal) bool {
		return signal == os.Interrupt
	}) {
		t.Fatalf("shutdownSignals() = %#v, want os.Interrupt", signals)
	}
	if !slices.ContainsFunc(signals, func(signal os.Signal) bool {
		return signal == syscall.SIGTERM
	}) {
		t.Fatalf("shutdownSignals() = %#v, want syscall.SIGTERM", signals)
	}
}

func TestFormatTypeScript(t *testing.T) {
	t.Parallel()

	t.Run("ShouldMatchRepositoryFormatter", func(t *testing.T) {
		t.Parallel()

		formatted, err := formatTypeScript(
			t.Context(),
			"sdk/typescript/src/generated/contracts.ts",
			[]byte("export type Value =\n  | \"a\"\n  | \"b\";\n"),
		)
		if err != nil {
			t.Fatalf("formatTypeScript() error = %v", err)
		}
		if got, want := string(formatted), "export type Value = \"a\" | \"b\";\n"; got != want {
			t.Fatalf("formatTypeScript() = %q, want %q", got, want)
		}
	})

	t.Run("ShouldReturnContextErrorWhenCanceled", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := formatTypeScript(
			ctx,
			"sdk/typescript/src/generated/contracts.ts",
			[]byte("export type Value = \"a\";\n"),
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("formatTypeScript() error = %v, want context.Canceled", err)
		}
	})
}

func TestMarshalOpenAPI(t *testing.T) {
	t.Parallel()

	t.Run("ShouldMarshalTheDaemonOpenAPIContract", func(t *testing.T) {
		content, err := marshalOpenAPI()
		if err != nil {
			t.Fatalf("marshalOpenAPI() error = %v", err)
		}
		if !bytes.Contains(content, []byte(`"openapi": "3.0.3"`)) {
			t.Fatalf("marshalOpenAPI() missing version header: %s", string(content))
		}
		if !bytes.Contains(content, []byte(`"/api/status"`)) {
			t.Fatalf("marshalOpenAPI() missing status route: %s", string(content))
		}
	})
}

func TestGenerateFormattedSDKContracts(t *testing.T) {
	t.Parallel()

	t.Run("ShouldReturnContextErrorsFromFormatting", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := generateFormattedSDKContracts(
			ctx,
			filepath.Join(t.TempDir(), "sdk", "contracts.ts"),
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("generateFormattedSDKContracts() error = %v, want context.Canceled", err)
		}
	})
}

func TestGenerateFormattedLoopEnums(t *testing.T) {
	t.Parallel()

	t.Run("Should format generated loop enums", func(t *testing.T) {
		t.Parallel()

		content, err := generateFormattedLoopEnums(
			t.Context(),
			filepath.Join(t.TempDir(), "web", "loop-enums.ts"),
		)
		if err != nil {
			t.Fatalf("generateFormattedLoopEnums() error = %v", err)
		}
		if !bytes.Contains(content, []byte("Code generated by go run ./cmd/compozy-codegen loop-enums")) {
			t.Fatalf("generateFormattedLoopEnums() missing generated header: %s", string(content))
		}
		if !bytes.Contains(content, []byte(`"no-op"`)) {
			t.Fatalf("generateFormattedLoopEnums() missing no-op status: %s", string(content))
		}
		privateDeclarations := []string{
			"const LOOP_GENERATION_ORIGINS",
			"const LOOP_GATE_VERDICT_OUTCOMES",
			"const LOOP_METRIC_DIRECTIONS",
		}
		for _, declaration := range privateDeclarations {
			if !bytes.Contains(content, []byte(declaration)) {
				t.Errorf("generateFormattedLoopEnums() missing private declaration %q", declaration)
			}
			if bytes.Contains(content, []byte("export "+declaration)) {
				t.Errorf("generateFormattedLoopEnums() exported private declaration %q", declaration)
			}
		}
		if !bytes.Contains(content, []byte("export const LOOP_RUN_STATUSES")) {
			t.Error("generateFormattedLoopEnums() did not export runtime-consumed constants")
		}
	})

	t.Run("Should return context errors from formatting", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := generateFormattedLoopEnums(
			ctx,
			filepath.Join(t.TempDir(), "web", "loop-enums.ts"),
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("generateFormattedLoopEnums() error = %v, want context.Canceled", err)
		}
	})
}

func TestRemoveTemporaryFile(t *testing.T) {
	t.Run("ShouldIgnoreMissingFile", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "missing-openapi.json")
		if err := removeTemporaryFile(path); err != nil {
			t.Fatalf("removeTemporaryFile() error = %v, want nil", err)
		}
	})

	t.Run("ShouldReturnErrorWhenDirectoryDoesNotPermitDeletion", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("directory permission semantics differ on windows")
		}

		dir := filepath.Join(t.TempDir(), "locked")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatalf("os.Mkdir() error = %v", err)
		}

		path := filepath.Join(dir, "openapi.json")
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatalf("os.Chmod(%q) error = %v", dir, err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatalf("restore directory permissions: %v", err)
			}
		})

		err := removeTemporaryFile(path)
		if err == nil {
			t.Fatal("removeTemporaryFile() error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("removeTemporaryFile() error = %q, want path %q in message", err.Error(), path)
		}
	})
}
