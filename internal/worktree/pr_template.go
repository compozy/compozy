package worktree

import (
	"bytes"
	"context"
	"errors"
	"path"
	"strings"
	"sync"
	"unicode/utf8"
)

const prTemplateMaxBytes = 8_000

var defaultPRTemplatePaths = []string{
	".github/pull_request_template.md",
	".github/pull_request_template.txt",
	"pull_request_template.md",
	"pull_request_template.txt",
	"docs/pull_request_template.md",
	"docs/pull_request_template.txt",
}

type prTemplateCache struct {
	mu      sync.Mutex
	entries map[prTemplateKey]string
}

type prTemplateKey struct {
	checkout, commit, paths string
}

func (s *Service) detectPRTemplate(
	ctx context.Context,
	worktreePath string,
	base string,
	templatePaths []string,
) string {
	if base == "" {
		return ""
	}
	key := prTemplateKey{worktreePath, base, strings.Join(templatePaths, "\x00")}
	cacheable := fullCommitID.MatchString(base)
	if cacheable {
		s.prTemplates.mu.Lock()
		body, found := s.prTemplates.entries[key]
		s.prTemplates.mu.Unlock()
		if found {
			return body
		}
	}
	body, err := s.loadPRTemplate(ctx, worktreePath, base, templatePaths)
	if err != nil {
		return ""
	}
	if cacheable {
		s.prTemplates.mu.Lock()
		defer s.prTemplates.mu.Unlock()
		if s.prTemplates.entries == nil {
			s.prTemplates.entries = make(map[prTemplateKey]string)
		}
		if len(s.prTemplates.entries) >= 128 {
			for old := range s.prTemplates.entries {
				delete(s.prTemplates.entries, old)
				break
			}
		}
		s.prTemplates.entries[key] = body
	}
	return body
}

// Follow explicit locations first. If no explicit template matches, a directory-only
// listing can find fallback locations below the subtrees that the first pass skipped.
func (s *Service) loadPRTemplate(
	ctx context.Context, worktreePath, base string, templatePaths []string,
) (string, error) {
	groups := prTemplatePathGroups(templatePaths)
	dirs, entries := prTemplateTargets(groups)
	var directoryCandidates []string
	var skippedTrees, explicit bool
	visited := make(map[string]bool)
	args := []string{"ls-tree", "-z", base}
	for len(args) > 0 {
		var children []string
		visit := func(raw []byte) error {
			name, kind, err := parsePRTemplateEntry(raw)
			if err != nil {
				return err
			}
			lower := strings.ToLower(name)
			if kind == "tree" && !visited[name] {
				if dirs[lower] || inPRTemplateDirectory(lower) {
					visited[name] = true
					children = append(children, name+"/")
				} else {
					skippedTrees = true
				}
			}
			if kind != gitBlob {
				return nil
			}
			if _, wanted := entries[lower]; wanted {
				explicit = true
				entries[lower] = name
			}
			if len(directoryCandidates) < 2 && isPRTemplateDirectoryCandidate(lower) {
				directoryCandidates = append(directoryCandidates, name)
			}
			return nil
		}
		if err := s.readGitRecords(ctx, worktreePath, visit, args...); err != nil {
			return "", err
		}
		if len(children) == 0 && skippedTrees && !explicit && len(directoryCandidates) < 2 {
			fallback, err := s.unvisitedPRTemplateDirectories(ctx, worktreePath, base, visited)
			if err != nil {
				return "", err
			}
			children = fallback
			skippedTrees = false
		}
		if len(children) == 0 {
			break
		}
		args = append([]string{"--literal-pathspecs", "ls-tree", "-z", base, "--"}, children...)
	}
	name := selectPRTemplate(groups, entries, directoryCandidates)
	if name == "" {
		return "", nil
	}
	return s.readPRTemplateBlob(ctx, worktreePath, base, name)
}

// Git lists symbolic links as blobs. Only regular files can supply a template.
func parsePRTemplateEntry(raw []byte) (name, kind string, err error) {
	header, name, ok := strings.Cut(string(raw), "\t")
	fields := strings.Fields(header)
	if !ok || len(fields) != 3 || name == "" {
		return "", "", errors.New("worktree: invalid Git tree entry")
	}
	if fields[1] == gitBlob && fields[0] != "100644" && fields[0] != "100755" {
		return "", "", nil
	}
	return name, fields[1], nil
}

func (s *Service) unvisitedPRTemplateDirectories(
	ctx context.Context, worktreePath, base string, visited map[string]bool,
) ([]string, error) {
	var result []string
	visit := func(raw []byte) error {
		name := string(raw)
		if visited[name] || !strings.EqualFold(path.Base(name), "pull_request_template") {
			return nil
		}
		// The targeted traversal visits every descendant of each selected directory.
		if !inPRTemplateDirectory(strings.ToLower(path.Dir(name))) {
			result = append(result, name+"/")
		}
		return nil
	}
	if err := s.readGitRecords(ctx, worktreePath, visit, "ls-tree", "-r", "-d", "-z", "--name-only", base); err != nil {
		return nil, err
	}
	return result, nil
}

func prTemplateTargets(groups [][]string) (map[string]bool, map[string]string) {
	dirs := map[string]bool{".github": true, "docs": true}
	entries := make(map[string]string)
	for _, group := range groups {
		for _, name := range group {
			entries[name] = ""
			for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
				dirs[dir] = true
			}
		}
	}
	return dirs, entries
}

func selectPRTemplate(groups [][]string, entries map[string]string, directoryCandidates []string) string {
	for _, group := range groups {
		candidates := make([]string, 0, len(group))
		for _, candidate := range group {
			if actual := entries[candidate]; actual != "" {
				candidates = append(candidates, actual)
			}
		}
		if len(candidates) > 1 {
			return ""
		}
		if len(candidates) == 1 {
			return candidates[0]
		}
	}
	if len(directoryCandidates) != 1 {
		return ""
	}
	return directoryCandidates[0]
}

func prTemplatePathGroups(templatePaths []string) [][]string {
	if len(templatePaths) == 0 {
		templatePaths = defaultPRTemplatePaths
	}
	groups := make([][]string, 0, len(templatePaths))
	groupByStem := make(map[string]int, len(templatePaths))
	for _, candidate := range templatePaths {
		clean := path.Clean(strings.TrimSpace(candidate))
		if clean == "." || path.IsAbs(clean) || strings.HasPrefix(clean, "../") {
			continue
		}
		lower := strings.ToLower(clean)
		extension := path.Ext(lower)
		if extension != ".md" && extension != ".txt" {
			continue
		}
		stem := strings.TrimSuffix(lower, extension)
		if index, ok := groupByStem[stem]; ok {
			groups[index] = append(groups[index], lower)
			continue
		}
		groupByStem[stem] = len(groups)
		groups = append(groups, []string{lower})
	}
	return groups
}

func isPRTemplateDirectoryCandidate(lower string) bool {
	if !strings.HasSuffix(lower, ".md") && !strings.HasSuffix(lower, ".txt") {
		return false
	}
	return inPRTemplateDirectory(lower)
}

func inPRTemplateDirectory(lower string) bool {
	return strings.Contains("/"+lower+"/", "/pull_request_template/")
}

func (s *Service) readPRTemplateBlob(ctx context.Context, worktreePath, base, name string) (string, error) {
	stdout, _, err := s.runner.Run(ctx, worktreePath, "show", base+":"+name)
	if err != nil || bytes.IndexByte(stdout, 0) >= 0 {
		return "", err
	}
	if len(stdout) > prTemplateMaxBytes {
		stdout = stdout[:prTemplateMaxBytes]
		for len(stdout) > 0 && !utf8.Valid(stdout) {
			stdout = stdout[:len(stdout)-1]
		}
	}
	return strings.TrimSpace(string(stdout)), nil
}
