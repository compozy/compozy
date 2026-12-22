package sessioncheckpoint

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

var ErrSkippedPathConflict = errors.New("an excluded or unsafe path conflicts with the checkpoint")

// Keep the source scope and each file separate. Git applies directory precedence and negation on replay.
func (c checkout) ignoreRules(ctx context.Context, dirs map[string]bool) ([]string, error) {
	rules := []string{c.scope}
	if err := c.excludes(ctx, &rules); err != nil {
		return nil, err
	}
	// A directory can contain only ignored files, including its own .gitignore.
	ignored, err := c.source.run(
		ctx,
		"ls-files",
		"--others",
		"--ignored",
		"--directory",
		"--exclude-standard",
		"-z",
		"--",
		".",
	)
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(string(ignored), "\x00") {
		if name == "" {
			continue
		}
		for dir := path.Dir(strings.TrimSuffix(name, "/")); !dirs[dir]; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	locations := make(map[string]bool)
	for dir := range dirs {
		locations[path.Join(c.scope, dir)] = true
	}
	for dir := c.scope; dir != "."; dir = path.Dir(dir) {
		locations[path.Dir(dir)] = true
	}
	for _, dir := range slices.Sorted(maps.Keys(locations)) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := path.Join(dir, ".gitignore")
		local, err := localPath(name)
		if err != nil {
			return nil, err
		}
		if err := appendRule(&rules, name, filepath.Join(c.top, local), false); err != nil {
			return nil, err
		}
	}
	return rules, nil
}

func (g gitRepo) effectiveExcludes(ctx context.Context) (string, bool, error) {
	file, err := g.value(ctx, "config", "--path", "--get", "core.excludesFile")
	if err != nil && !exited(err, 1) {
		return "", false, err
	}
	if file == "" {
		config := os.Getenv("XDG_CONFIG_HOME")
		if config == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", false, err
			}
			config = filepath.Join(home, ".config")
		}
		return filepath.Join(config, "git", "ignore"), false, nil
	}
	if filepath.IsAbs(file) {
		return file, true, nil
	}
	top, err := g.value(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false, err
	}
	return filepath.Join(top, file), true, nil
}

func (c checkout) excludes(ctx context.Context, rules *[]string) error {
	exclude, err := c.source.value(ctx, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	start := len(*rules)
	if err := c.globalExcludes(rules); err != nil {
		return err
	}
	// The first unnamed rule is global. Reserve its position when only info/exclude exists.
	if len(*rules) == start {
		*rules = append(*rules, "", "")
	}
	return appendRule(rules, "", exclude, false)
}

func (c checkout) globalExcludes(rules *[]string) error {
	file := c.source.excludes
	if file == os.DevNull {
		return nil
	}
	err := appendRule(rules, "", file, c.excludesConfigured)
	if !errors.Is(err, fileutil.ErrSymlink) {
		return err
	}
	// Git follows links to this user-owned file. The target is then read without
	// links, so a later swap of any path component cannot select another file.
	target, resolveErr := filepath.EvalSymlinks(file)
	if resolveErr == nil {
		return appendRule(rules, "", target, true)
	}
	if !c.excludesConfigured && absent(file) {
		return nil
	}
	return errors.Join(err, resolveErr)
}

// absent separates a missing file from a dangling link in its path.
func absent(file string) bool {
	for {
		if _, err := os.Lstat(file); err == nil {
			_, err = os.Stat(file)
			return err == nil
		} else if !errors.Is(err, os.ErrNotExist) || filepath.Dir(file) == file {
			return false
		}
		file = filepath.Dir(file)
	}
}

func appendRule(rules *[]string, name, file string, required bool) error {
	data, _, err := fileutil.ReadRegularFile(file)
	// Git skips symlinked .gitignore files.
	if (!required && errors.Is(err, os.ErrNotExist)) || (name != "" && errors.Is(err, fileutil.ErrSymlink)) {
		return nil
	}
	if err != nil {
		return err
	}
	*rules = append(*rules, name, base64.StdEncoding.EncodeToString(data))
	return nil
}

func (g gitRepo) ignored(ctx context.Context, names []string) (map[string]bool, error) {
	found := make(map[string]bool)
	if len(names) == 0 {
		return found, nil
	}
	if g.excludes == "" {
		file, _, err := g.effectiveExcludes(ctx)
		if err != nil {
			return nil, err
		}
		g.excludes = file
	}
	input := strings.NewReader("./" + strings.Join(names, "\x00./") + "\x00")
	data, err := g.input(ctx, input, "check-ignore", "--no-index", "--verbose", "-z", "--stdin")
	if err != nil && !exited(err, 1) {
		return nil, err
	}
	for record := string(data); record != ""; {
		_, fields, _ := strings.Cut(record, "\x00")
		_, fields, _ = strings.Cut(fields, "\x00")
		pattern, fields, _ := strings.Cut(fields, "\x00")
		name, tail, ok := strings.Cut(fields, "\x00")
		if !ok || name == "" {
			return nil, errors.New("invalid checkpoint ignore match")
		}
		if !strings.HasPrefix(pattern, "!") {
			found[strings.TrimPrefix(name, "./")] = true
		}
		record = tail
	}
	return found, nil
}

func (g gitRepo) baselineIgnored(ctx context.Context, rules, names []string) (_ map[string]bool, err error) {
	if len(rules) == 0 || len(names) == 0 {
		return nil, nil
	}
	if len(rules)%2 != 1 {
		return nil, ErrSkippedPathConflict
	}
	scope := rules[0]
	if scope != "." {
		if _, err := localPath(scope); err != nil {
			return nil, err
		}
	}
	scratch, err := os.MkdirTemp(g.dir, "rules-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	g.workTree = filepath.Join(scratch, "source")
	g.gitDir = filepath.Join(g.workTree, ".git")
	g.excludes = os.DevNull
	g.dir = filepath.Join(g.workTree, filepath.FromSlash(scope))
	if _, err := (gitRepo{dir: scratch}).run(ctx, "init", "--quiet", "--template=", g.workTree); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(g.dir, 0o700); err != nil {
		return nil, err
	}
	for i := 1; i < len(rules); i += 2 {
		data, err := base64.StdEncoding.DecodeString(rules[i+1])
		if err != nil {
			return nil, err
		}
		file, err := g.ruleFile(scratch, rules[i], i)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			return nil, err
		}
	}
	return g.ignored(ctx, names)
}

// Git handles the byte order mark and precedence of each exclude source independently.
func (g *gitRepo) ruleFile(scratch, name string, index int) (string, error) {
	if name == "" {
		switch index {
		case 1:
			g.excludes = filepath.Join(scratch, "excludes")
			return g.excludes, nil
		case 3:
			return filepath.Join(g.gitDir, "info", "exclude"), nil
		default:
			return "", ErrSkippedPathConflict
		}
	}
	local, err := localPath(name)
	if err != nil || path.Base(name) != ".gitignore" {
		return "", ErrSkippedPathConflict
	}
	return filepath.Join(g.workTree, local), nil
}
