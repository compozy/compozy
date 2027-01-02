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
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/redact"
)

// FirstTaskScope lists the tracked paths that the daemon showed before confirmation.
// Both the initial input and ACP callbacks use the same non-following reader.
type FirstTaskScope struct {
	Root     string
	Paths    []string
	captured map[string]firstTaskFile
}

const FirstTaskFileLimit = 4096

type firstTaskFile struct {
	info os.FileInfo
	text string
}

// Capture freezes the authorized input before the provider starts. A later callback can
// retrieve the same bytes only while the original regular file still occupies that path.
func (s *FirstTaskScope) Capture() (map[string]string, error) {
	files := make(map[string]string, len(s.Paths))
	s.captured = make(map[string]firstTaskFile, len(s.Paths))
	for _, path := range s.Paths {
		file, err := s.open(path)
		if err != nil {
			return nil, err
		}
		snapshot, err := captureFirstTaskFile(file)
		if err != nil {
			return nil, err
		}
		s.captured[path] = snapshot
		files[path] = snapshot.text
	}
	return files, nil
}

func captureFirstTaskFile(f *os.File) (snapshot firstTaskFile, err error) {
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return snapshot, err
	}
	data, err := io.ReadAll(io.LimitReader(f, FirstTaskFileLimit))
	if err != nil {
		return snapshot, err
	}
	snapshot.info = info
	snapshot.text = redact.String(strings.ToValidUTF8(string(data), string(utf8.RuneError)))
	return snapshot, nil
}

func (s FirstTaskScope) Read(path string) (text string, err error) {
	snapshot, ok := s.captured[path]
	if !ok {
		return "", ErrPermissionDenied
	}
	f, err := s.open(path)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	current, err := f.Stat()
	if err != nil || !os.SameFile(snapshot.info, current) {
		return "", ErrPermissionDenied
	}
	return snapshot.text, nil
}

func (s FirstTaskScope) open(path string) (*os.File, error) {
	if s.Root == "" || !fs.ValidPath(path) || strings.Contains(path, "\\") {
		return nil, ErrPermissionDenied
	}
	if !slices.Contains(s.Paths, path) {
		return nil, ErrPermissionDenied
	}
	if !filepath.IsAbs(s.Root) || !filepath.IsLocal(filepath.FromSlash(path)) {
		return nil, ErrPermissionDenied
	}
	// Open each component relative to its parent without following links or reparse points.
	f, err := fileutil.OpenRegularFile(filepath.Join(s.Root, filepath.FromSlash(path)))
	if err != nil {
		return nil, ErrPermissionDenied
	}
	return f, nil
}

func (o *StartOpts) RestrictFirstTask(scope *FirstTaskScope) error {
	if scope == nil || o.PreferredModel == "" || !providerexec.IsDirectClaudeAgentBridge(o.Command) ||
		o.ManagedProviderMCP {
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
