package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/redact"
)

type moveDefinition struct {
	key            agentmemory.Key
	agent          *config.AgentDef
	base, relative string
	files          map[string][]byte
}

func moveBlocked() error { return &instancemove.Refusal{Code: instancemove.Blocked} }

func (s *instanceMoveState) definition(
	ctx context.Context,
	x *instancemove.Transfer,
	e instancemove.Endpoint,
) (moveDefinition, error) {
	var d moveDefinition
	if config.ValidateAuthoredAgentName(x.AgentName) != nil || filepath.Base(x.AgentName) != x.AgentName {
		return d, moveBlocked()
	}
	b := s.state
	resolver := instanceDefinitions{workspaces: b.workspaceResolver, profiles: b.profiles}
	w, err := resolver.resolveWorkspace(ctx, e.ProfileID, e.WorkspaceID)
	if err != nil {
		return d, err
	}
	catalog := agentCatalogDependency(
		b.agentCatalog,
		agentSidecarCatalogs{soul: b.soulCatalog, heartbeat: b.heartbeatCatalog},
	)
	if catalog == nil {
		return d, moveBlocked()
	}
	entries, err := catalog.ListAgentsForWorkspace(ctx, &w)
	if err != nil {
		return d, err
	}
	d.key = agentmemory.Key{Agent: x.AgentName, ProfileID: e.ProfileID, Origin: "user"}
	d.base = w.ProfileRoot
	d.relative = filepath.Join(config.AgentsDirName, x.AgentName)
	if e.WorkspaceID != "" {
		d.base = w.RootDir
		d.relative = filepath.Join(".compozy", config.AgentsDirName, x.AgentName)
		d.key.Origin = "workspace-" + e.WorkspaceID
	}
	for i := range entries {
		entry := &entries[i]
		if entry.Def.Name != x.AgentName {
			continue
		}
		if entry.MemoryOrigin == "" {
			return d, moveBlocked()
		}
		d.key.Origin = entry.MemoryOrigin
		d.agent = &entry.Def
		content, err := portableAgent(&entry.Def)
		if err != nil {
			return d, err
		}
		d.files = map[string][]byte{config.AgentDefinitionFileName: content}
		if filepath.Base(entry.Def.SourcePath) == config.AgentDefinitionFileName {
			err = d.readFiles(filepath.Dir(entry.Def.SourcePath), x.MaxPayloadBytes-int64(len(content)))
		}
		return d, err
	}
	return d, nil
}

func portableAgent(def *config.AgentDef) ([]byte, error) {
	draft := config.AgentDefinitionDraftFromDef(*def)
	draft.SessionEnv, draft.MCPServers, draft.Hooks, draft.PermissionRules = nil, nil, nil, nil
	draft.Permissions, draft.SessionApproval, draft.WorkspaceAccess, draft.Command = "", "", "", ""
	for i := range draft.FallbackChain {
		draft.FallbackChain[i].SessionEnv = nil
		draft.FallbackChain[i].Command = ""
	}
	raw, _, err := config.RenderAgentDefinition(draft)
	if err == nil && redact.String(string(raw)) != string(raw) {
		return nil, moveBlocked()
	}
	return raw, err
}

func portableFile(name string) bool {
	if !fs.ValidPath(name) || len(name) > instancemove.MaxDefinitionPathBytes || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	switch name {
	case config.AgentDefinitionFileName, "SOUL.md", "HEARTBEAT.md":
		return true
	}
	if !strings.HasPrefix(name, "skills/") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".sh", ".py", ".js", ".ts", ".css", ".html", ".svg":
		return true
	}
	return false
}

func (d *moveDefinition) readFiles(dir string, remaining int64) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path == "." || path == "skills" ||
				strings.HasPrefix(path, "skills/") && !strings.HasPrefix(entry.Name(), ".") {
				return nil
			}
			return fs.SkipDir
		}
		if path == config.AgentDefinitionFileName || !portableFile(path) {
			return nil
		}
		if !entry.Type().IsRegular() || len(d.files) >= instancemove.MaxDefinitionFiles {
			return moveBlocked()
		}
		f, err := root.Open(path)
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(f, remaining+1))
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		remaining -= int64(len(raw))
		if remaining < 0 || unsafeMoveFile(raw) {
			return moveBlocked()
		}
		d.files[path] = raw
		return nil
	})
}

// The envelope stores file bytes as base64. Inspect JSON skill files before that conversion.
func unsafeMoveFile(raw []byte) bool {
	text := string(raw)
	return redact.String(text) != text || redact.RegisteredSecretSnapshot().NeedsPayloadRedaction(text)
}

func moveHash(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func definitionDigest(files map[string][]byte) (instancemove.Definition, error) {
	def := instancemove.Definition{Files: map[string]string{}}
	for name, data := range files {
		def.Files[name] = moveHash(data)
	}
	raw, err := json.Marshal(def.Files, json.Deterministic(true))
	def.Digest = moveHash(raw)
	return def, err
}

func (d *moveDefinition) conflicts(src instancemove.Definition) []instancemove.Item {
	if len(d.files) == 0 {
		return nil
	}
	names := maps.Clone(src.Files)
	if names == nil {
		names = map[string]string{}
	}
	for key := range d.files {
		if _, ok := names[key]; !ok {
			names[key] = ""
		}
	}
	var out []instancemove.Item
	for _, key := range slices.Sorted(maps.Keys(names)) {
		content, exists := d.files[key]
		detail := "changed"
		switch {
		case !exists:
			detail = "source_only"
		case names[key] == "":
			detail = "target_only"
		case names[key] == moveHash(content):
			continue
		}
		out = append(
			out,
			instancemove.Item{
				Code:       "definition_conflict",
				Name:       key,
				Detail:     detail,
				Count:      1,
				ResourceID: d.key.Agent,
			},
		)
	}
	return out
}

func (d *moveDefinition) validate(files map[string][]byte) error {
	if len(files) > instancemove.MaxDefinitionFiles {
		return moveBlocked()
	}
	agent, err := config.ParseAgentDef(files[config.AgentDefinitionFileName])
	if err != nil || agent.Name != d.key.Agent {
		return moveBlocked()
	}
	sanitized, err := portableAgent(&agent)
	if err != nil || !bytes.Equal(sanitized, files[config.AgentDefinitionFileName]) {
		return moveBlocked()
	}
	for name, raw := range files {
		if !portableFile(name) || unsafeMoveFile(raw) {
			return moveBlocked()
		}
	}
	digest, err := definitionDigest(files)
	if err != nil {
		return err
	}
	if len(d.conflicts(digest)) > 0 {
		return moveBlocked()
	}
	return nil
}

func (d *moveDefinition) install(files map[string][]byte) error {
	if err := d.validate(files); err != nil {
		return err
	}
	if d.files != nil {
		return nil
	}
	root, err := os.OpenRoot(d.base)
	if err != nil {
		return err
	}
	defer root.Close()
	// Publish AGENT.md last. An interrupted copy can resume without replacing existing files.
	keys := slices.Sorted(maps.Keys(files))
	keys = slices.DeleteFunc(keys, func(name string) bool { return name == config.AgentDefinitionFileName })
	for _, name := range append(keys, config.AgentDefinitionFileName) {
		path := filepath.Join(d.relative, name)
		if err := root.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := writeMoveFile(root, path, files[name]); err != nil {
			return err
		}
	}
	return nil
}

func writeMoveFile(root *os.Root, name string, content []byte) error {
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() || info.Size() != int64(len(content)) {
			return moveBlocked()
		}
		old, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if !bytes.Equal(old, content) {
			return moveBlocked()
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := name + ".move-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = root.Link(tmp, name)
	}
	return errors.Join(err, root.Remove(tmp))
}
