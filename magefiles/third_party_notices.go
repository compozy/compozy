//go:build mage

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/module"
)

const releaseNoticesFile = "THIRD_PARTY_NOTICES.md"

var noticeLicenseName = regexp.MustCompile("^(LICEN[CS]E|COPYING)")

type noticeModule struct {
	Path    string
	Version string
	Dir     string
	Main    bool
	Replace *noticeModule
}

// ThirdPartyNotices includes the union of packages linked on all supported platforms.
// Desktop and standalone builds read the same pinned Web assets.
func ThirdPartyNotices() error {
	ctx := context.Background()
	modules := map[string]noticeModule{}
	for _, target := range [][2]string{
		{"darwin", "amd64"}, {"darwin", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"},
	} {
		cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-json=Module", ".")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+target[0], "GOARCH="+target[1])
		cmd.Stderr = os.Stderr
		data, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("list linked modules for %s/%s: %w", target[0], target[1], err)
		}
		if err := readNoticeModules(bytes.NewReader(data), modules); err != nil {
			return err
		}
	}
	data, err := renderGoNotices(modules)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	out.WriteString("# CompozyOS licenses\n\n")
	if err := appendNoticeFile(&out, "LICENSE"); err != nil {
		return err
	}
	out.WriteString("\n## Go standard library\n\n")
	root, err := exec.CommandContext(ctx, "go", "env", "GOROOT").Output()
	if err != nil {
		return fmt.Errorf("locate Go standard library: %w", err)
	}
	goRoot := strings.TrimSpace(string(root))
	if !filepath.IsAbs(goRoot) {
		return errors.New("go env GOROOT must return an absolute path")
	}
	if err := appendNoticeFile(&out, filepath.Join(goRoot, "LICENSE")); err != nil {
		return err
	}
	out.Write(data)
	if err := appendFontNotices(&out); err != nil {
		return err
	}
	webModule, err := webAssetsModuleDir(ctx)
	if err != nil {
		return err
	}
	if err := appendNoticeFile(&out, filepath.Join(webModule, webAssetsModuleDistDir, releaseNoticesFile)); err != nil {
		return err
	}
	for _, dir := range []string{".artifacts", "internal/api/httpapi/notices"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, releaseNoticesFile), out.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func readNoticeModules(r io.Reader, modules map[string]noticeModule) error {
	decoder := json.NewDecoder(r)
	for {
		var pkg struct{ Module *noticeModule }
		if err := decoder.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read linked module: %w", err)
		}
		m := pkg.Module
		if m == nil || m.Main || m.Path == webAssetsModulePath || m.Path == webAssetsSourceRepository+"/sdk/go" {
			continue
		}
		if m.Replace != nil {
			m = m.Replace
		}
		if m.Dir == "" || m.Version == "" {
			return fmt.Errorf("missing module source for %s", m.Path)
		}
		modules[m.Path+"@"+m.Version] = *m
	}
}

func renderGoNotices(modules map[string]noticeModule) ([]byte, error) {
	var out bytes.Buffer
	for _, key := range slices.Sorted(maps.Keys(modules)) {
		m := modules[key]
		entries, err := os.ReadDir(m.Dir)
		if err != nil {
			return nil, err
		}
		name, err := module.EscapePath(m.Path)
		if err != nil {
			return nil, err
		}
		version, err := module.EscapeVersion(m.Version)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&out, "\n## %s\n\n[Source archive](https://proxy.golang.org/%s/@v/%s.zip)\n\n", key, name, version)
		licensed := false
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				continue
			}
			file := strings.ToUpper(entry.Name())
			if strings.HasSuffix(file, ".GO") {
				continue
			}
			license := noticeLicenseName.MatchString(file)
			if !license && !strings.HasPrefix(file, "NOTICE") && !strings.HasPrefix(file, "COPYRIGHT") {
				continue
			}
			if err := appendNoticeFile(&out, filepath.Join(m.Dir, entry.Name())); err != nil {
				return nil, err
			}
			licensed = licensed || license
		}
		if !licensed {
			return nil, fmt.Errorf("no license for linked module %s", key)
		}
	}
	return out.Bytes(), nil
}

func appendFontNotices(out *bytes.Buffer) error {
	manifest, err := os.ReadFile("web/package.json")
	if err != nil {
		return err
	}
	var pkg struct{ Dependencies map[string]string }
	if err := json.Unmarshal(manifest, &pkg); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(pkg.Dependencies)) {
		if !strings.HasPrefix(name, "@fontsource-variable/") {
			continue
		}
		fmt.Fprintf(out, "\n## %s@%s\n\n", name, pkg.Dependencies[name])
		if err := appendNoticeFile(out, filepath.Join("web", "node_modules", name, "LICENSE")); err != nil {
			return err
		}
	}
	return nil
}

func appendNoticeFile(out *bytes.Buffer, path string) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read notice %q: %w", path, err)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return fmt.Errorf("empty notice %q", path)
	}
	out.Write(bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n")))
	out.WriteString("\n\n")
	return nil
}
