package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	MaxPackPaths = 64
	MaxPackFiles = 500
	MaxPackBytes = 50 << 20
)

type PackInput struct {
	WorkingDir, CheckoutRoot, ProjectRoot, Commit, Destination string
	Files, ReturnFiles, HandoffFiles                           []string
	// A nil list permits both roots. An explicit empty list permits neither.
	AllowedRoots []string
}

type CollectInput struct {
	WorktreePath, Destination string
	Input                     FilePack
}

type FilePack struct {
	Commit         string       `json:"commit"`
	Path           string       `json:"path"`
	Files          []PackedFile `json:"files"`
	ReturnFiles    []string     `json:"return_files,omitempty"`
	Listed         []string     `json:"listed,omitempty"`
	MissingHandoff []string     `json:"missing_handoff,omitempty"`
}

type PackedFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type SkippedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type FileError struct{ Code, Message string }

func (e *FileError) Error() string { return e.Message }

func fileLimit(value, limit int64, unit string) error {
	return &FileError{
		"files_too_large",
		fmt.Sprintf("The files need %d %s and the limit is %d %s. Nothing was started.", value, unit, limit, unit),
	}
}

func fileConflict(a, b string) error {
	return &FileError{"file_path_conflict", fmt.Sprintf("%s and %s go to the same path. Nothing was started.", a, b)}
}

func fileDenied(name, reason string) error {
	message := map[string]string{"credential": "it can contain credentials", "link": "it is a link", "agent_configuration": "an agent loads it as instructions", "outside": "it is outside this project", "type": "it is not a regular file"}[reason]
	if reason == "not_ignored" {
		return &FileError{
			"file_not_ignored",
			fmt.Sprintf("%s is not ignored by Git. Commit it, and the subagent gets it with the commit.", name),
		}
	}
	return &FileError{"file_not_allowed", fmt.Sprintf("%s cannot be sent: %s. Nothing was started.", name, message)}
}

func safePackName(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if fileutil.ValidatePathComponent(part) != nil || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func packExclusion(name string) string {
	if !safePackName(name) {
		return "outside"
	}
	if fileutil.Sensitive(name) {
		return "credential"
	}
	prev := ""
	for part := range strings.SplitSeq(strings.ToLower(name), "/") {
		switch part {
		case "agents.md",
			"agents.override.md",
			"claude.md",
			"claude.local.md",
			"gemini.md",
			".mcp.json",
			".cursorrules",
			"skill.md",
			".claude",
			".codex",
			".cursor",
			".gemini",
			".opencode",
			".agents":
			return "agent_configuration"
		case "agents", "skills", "profiles", "config.toml":
			if prev == ".compozy" {
				return "agent_configuration"
			}
		}
		prev = part
	}
	return ""
}

type packSource struct{ root, name string }

func (p packSource) absolute() string { return filepath.Join(p.root, filepath.FromSlash(p.name)) }

func (in *PackInput) locate(raw string) (packSource, error) {
	name := filepath.FromSlash(raw)
	if raw == "" || slices.Contains(strings.Split(filepath.ToSlash(name), "/"), "..") {
		return packSource{}, fileDenied(raw, "outside")
	}
	for _, base := range []string{in.WorkingDir, in.CheckoutRoot, in.ProjectRoot} {
		if base == "" {
			continue
		}
		full := filepath.Clean(name)
		if !filepath.IsAbs(name) {
			full = filepath.Join(base, name)
		}
		root := in.CheckoutRoot
		if ok, _ := fileutil.PathWithinRoot(root, full); !ok {
			root = in.ProjectRoot
		}
		rel, err := filepath.Rel(root, full)
		if root == "" || err != nil || !safePackName(filepath.ToSlash(rel)) {
			return packSource{}, fileDenied(raw, "outside")
		}
		if in.AllowedRoots != nil && !slices.ContainsFunc(in.AllowedRoots, func(limit string) bool {
			ok, err := fileutil.PathWithinRoot(limit, full)
			return err == nil && ok
		}) {
			return packSource{}, fileDenied(raw, "outside")
		}
		src := packSource{root, filepath.ToSlash(rel)}
		f, err := fileutil.OpenRegularFile(full)
		if err == nil {
			return src, f.Close()
		}
		if errors.Is(err, fileutil.ErrDirectory) {
			return src, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return packSource{}, sourceError(raw, err)
		}
		if filepath.IsAbs(name) {
			break
		}
	}
	return packSource{}, &FileError{"file_not_found", fmt.Sprintf("%s does not exist. Nothing was started.", raw)}
}

func sourceError(name string, err error) error {
	if errors.Is(err, fileutil.ErrSymlink) {
		return fileDenied(name, "link")
	}
	return fileDenied(name, "type")
}

type selection struct {
	returning bool
	seen      map[string]packSource
	names     []string
	skipped   []SkippedFile
}

func (sel *selection) reject(name, reason string) error {
	if !sel.returning {
		return fileDenied(name, reason)
	}
	if reason == "outside" || reason == "type" {
		reason = "link"
	}
	if len(sel.skipped) < 20 {
		sel.skipped = append(sel.skipped, SkippedFile{name, reason})
	}
	return nil
}

func (sel *selection) add(ctx context.Context, src packSource, recursive bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	reason := packExclusion(src.name)
	if reason == "outside" || reason != "" && !sel.returning {
		return sel.reject(src.name, reason)
	}
	file, err := fileutil.OpenRegularFile(src.absolute())
	if errors.Is(err, fileutil.ErrDirectory) {
		if !recursive {
			return nil
		}
		d, err := fileutil.OpenDirectory(src.absolute())
		if err != nil {
			return sourceError(src.name, err)
		}
		children, err := d.ReadDir()
		if err = errors.Join(err, d.Close()); err != nil {
			return err
		}
		slices.Sort(children)
		for _, child := range children {
			if err := sel.add(ctx, packSource{src.root, path.Join(src.name, child)}, true); err != nil {
				return err
			}
		}
		return nil
	}
	if err != nil {
		if sel.returning && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if errors.Is(err, fileutil.ErrSymlink) || errors.Is(err, fileutil.ErrNotRegular) {
			return sel.reject(src.name, "link")
		}
		return err
	}
	linked, linkErr := packLinked(file)
	if err = errors.Join(linkErr, file.Close()); err != nil {
		return err
	}
	if reason != "" {
		return sel.reject(src.name, reason)
	}
	if linked {
		return sel.reject(src.name, "link")
	}
	key := strings.ToLower(src.name)
	if prior, ok := sel.seen[key]; ok {
		if prior != src {
			return fileConflict(prior.absolute(), src.absolute())
		}
		return nil
	}
	sel.seen[key] = src
	sel.names = append(sel.names, src.name)
	if !sel.returning && len(sel.names) > MaxPackFiles {
		return fileLimit(int64(len(sel.names)), MaxPackFiles, "files")
	}
	return nil
}

// PackFiles snapshots the selected ignored files before the caller enters the queue.
func (s *Service) PackFiles(ctx context.Context, in PackInput) (FilePack, error) {
	if n := max(len(in.Files), len(in.ReturnFiles)); n > MaxPackPaths {
		return FilePack{}, fileLimit(int64(n), MaxPackPaths, "paths")
	}
	pack := FilePack{Commit: in.Commit, Path: in.Destination}
	for _, raw := range in.ReturnFiles {
		name := strings.TrimSuffix(filepath.ToSlash(raw), "/")
		if !safePackName(name) {
			return FilePack{}, fileDenied(raw, "outside")
		}
		pack.ReturnFiles = append(pack.ReturnFiles, name)
	}
	sel := selection{seen: make(map[string]packSource)}
	for _, name := range in.Files {
		src, err := in.locate(name)
		if err != nil {
			return FilePack{}, err
		}
		pack.Listed = append(pack.Listed, src.name)
		if err = sel.add(ctx, src, true); err != nil {
			return FilePack{}, err
		}
	}
	hints := make(map[string]string)
	names := slices.Clone(sel.names)
	for _, raw := range in.HandoffFiles {
		src, err := in.locate(raw)
		if err == nil && !pack.includes(src.name) {
			hints[raw] = src.name
			names = append(names, src.name)
		}
	}
	ignored, err := s.ignoredAt(ctx, in.CheckoutRoot, in.Commit, names)
	if err != nil {
		return FilePack{}, err
	}
	for _, raw := range in.HandoffFiles {
		if ignored[hints[raw]] {
			pack.MissingHandoff = append(pack.MissingHandoff, raw)
		}
	}
	for _, name := range sel.names {
		if !ignored[name] {
			return FilePack{}, fileDenied(name, "not_ignored")
		}
	}
	if err = sel.save(ctx, &pack, nil); err != nil {
		return FilePack{}, err
	}
	return pack, nil
}

func (p *FilePack) includes(name string) bool {
	for _, listed := range p.Listed {
		if strings.HasPrefix(strings.ToLower(name)+"/", strings.ToLower(listed)+"/") {
			return true
		}
	}
	return false
}

// CollectFiles stores requested outputs and changed inputs outside both checkouts.
func (s *Service) CollectFiles(ctx context.Context, in CollectInput) (FilePack, []SkippedFile, error) {
	pack := FilePack{Commit: in.Input.Commit, Path: in.Destination}
	sel := selection{returning: true, seen: make(map[string]packSource)}
	if len(in.Input.Files) > MaxPackFiles {
		return FilePack{}, nil, fileLimit(int64(len(in.Input.Files)), MaxPackFiles, "files")
	}
	if len(in.Input.ReturnFiles) > MaxPackPaths {
		return FilePack{}, nil, fileLimit(int64(len(in.Input.ReturnFiles)), MaxPackPaths, "paths")
	}
	for _, name := range in.Input.ReturnFiles {
		if !safePackName(name) {
			return FilePack{}, nil, fileDenied(name, "outside")
		}
		if err := sel.add(ctx, packSource{in.WorktreePath, name}, true); err != nil {
			return FilePack{}, sel.skipped, err
		}
	}
	unchanged := make(map[string]string)
	for _, entry := range in.Input.Files {
		if reason := packExclusion(entry.Path); reason != "" {
			return FilePack{}, nil, fileDenied(entry.Path, reason)
		}
		if _, explicit := sel.seen[strings.ToLower(entry.Path)]; explicit {
			continue
		}
		if err := sel.add(ctx, packSource{in.WorktreePath, entry.Path}, false); err != nil {
			return FilePack{}, sel.skipped, err
		}
		unchanged[entry.Path] = entry.Digest
	}
	ignored, err := s.ignoredAt(ctx, in.WorktreePath, pack.Commit, sel.names)
	if err != nil {
		return FilePack{}, sel.skipped, err
	}
	if len(sel.names) == 0 {
		return pack, sel.skipped, nil
	}
	head, err := s.ResolveCommit(ctx, in.WorktreePath, "HEAD")
	if err != nil {
		return FilePack{}, sel.skipped, err
	}
	committed, _, err := s.packTree(ctx, in.WorktreePath, head, sel.names)
	if err != nil {
		return FilePack{}, sel.skipped, err
	}
	keep := sel.names[:0]
	for _, name := range sel.names {
		switch {
		case committed[name]:
			_ = sel.reject(name, "committed")
		case !ignored[name]:
			_ = sel.reject(name, "not_ignored")
		default:
			keep = append(keep, name)
		}
	}
	sel.names = keep
	if err = sel.save(ctx, &pack, unchanged); err != nil {
		return FilePack{}, sel.skipped, err
	}
	return pack, sel.skipped, nil
}

// ResolvePackInput pins the caller's base before admission can queue the child.
func (s *Service) ResolvePackInput(
	ctx context.Context,
	workspaceID, profileID, worktreeID, cwd, ref string,
) (PackInput, error) {
	ws, err := s.resolveProfileWorkspace(ctx, workspaceID, profileID)
	if err != nil {
		return PackInput{}, err
	}
	in := PackInput{ProjectRoot: ws.Root, CheckoutRoot: ws.Root, WorkingDir: cwd}
	if worktreeID != "" {
		wt, err := s.Get(ctx, workspaceID, worktreeID)
		if err != nil {
			return PackInput{}, err
		}
		in.CheckoutRoot = wt.Path
		if inside, _ := fileutil.PathWithinRoot(wt.Path, cwd); !inside {
			in.WorkingDir = wt.Path
		}
	}
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "-") {
		return PackInput{}, ErrRefInvalid
	}
	in.Commit, err = s.ResolveCommit(ctx, in.CheckoutRoot, ref)
	return in, err
}
