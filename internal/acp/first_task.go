package acp

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerexec"
)

// FirstTaskScope lists the tracked paths that the daemon showed before confirmation.
// The provider receives only the captured input. It never opens a project file.
type FirstTaskScope struct {
	Root  string
	Paths []string
}

const FirstTaskFileLimit = 4096

func (s FirstTaskScope) Read(path string) (text string, err error) {
	if s.Root == "" || !fs.ValidPath(path) || strings.Contains(path, "\\") {
		return "", ErrPermissionDenied
	}
	if !slices.Contains(s.Paths, path) {
		return "", ErrPermissionDenied
	}
	resolved, err := filepath.EvalSymlinks(s.Root)
	if err != nil || resolved != s.Root {
		return "", ErrPermissionDenied
	}
	original, err := os.Lstat(s.Root)
	if err != nil || !original.IsDir() {
		return "", ErrPermissionDenied
	}
	root, err := os.OpenRoot(s.Root)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(original, current) {
		return "", ErrPermissionDenied
	}
	// Reject links in every component. Pin each opened directory before descending.
	return readFirstTaskPath(root, filepath.FromSlash(path))
}

func readFirstTaskPath(root *os.Root, path string) (text string, err error) {
	name, rest, nested := strings.Cut(path, string(filepath.Separator))
	info, err := root.Lstat(name)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrPermissionDenied
	}
	if nested {
		dir, openErr := root.OpenRoot(name)
		if openErr != nil {
			return "", ErrPermissionDenied
		}
		defer func() { err = errors.Join(err, dir.Close()) }()
		current, statErr := dir.Stat(".")
		if statErr != nil || !os.SameFile(info, current) {
			return "", ErrPermissionDenied
		}
		return readFirstTaskPath(dir, rest)
	}
	if !info.Mode().IsRegular() {
		return "", ErrPermissionDenied
	}
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return "", ErrPermissionDenied
	}
	data, err := io.ReadAll(io.LimitReader(f, FirstTaskFileLimit))
	if err != nil {
		return "", err
	}
	return strings.ToValidUTF8(string(data), string(utf8.RuneError)), nil
}

func (o *StartOpts) RestrictFirstTask(scope *FirstTaskScope) error {
	if scope == nil || o.PreferredModel == "" || !providerexec.IsClaudeAgentBridge(o.Command) || o.ManagedProviderMCP {
		return ErrTriageUnsupported
	}
	o.SetExecutionPolicy(ExecutionPolicyTriage)
	o.PermissionPolicy.FirstTask = scope
	o.Permissions = config.PermissionModeDenyAll
	o.InputOnly = true
	o.IsolateProviderMCP = true
	o.CheckInTools = false
	o.MCPServers = nil
	o.MCPStartup = nil
	return nil
}
