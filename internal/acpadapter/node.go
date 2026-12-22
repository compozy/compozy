package acpadapter

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/execabs"
)

const (
	nodeVersionTimeout = 5 * time.Second
	nodeVersionMaxAge  = 10 * time.Minute
	nodeVersionLimit   = 64
)

// nodeKey includes the directory, because a version manager can put one shim on
// PATH that selects a Node version for each project.
type nodeKey struct {
	path, dir string
	size      int64
	modified  time.Time
}

type nodeVersion struct {
	version string
	readAt  time.Time
}

var nodeVersions = struct {
	sync.Mutex
	known map[nodeKey]nodeVersion
}{known: make(map[nodeKey]nodeVersion)}

// NodeVersion returns the version of a Node executable. An empty result means
// that the version is unknown. A shim can lag by nodeVersionMaxAge.
func NodeVersion(ctx context.Context, node, dir string, env []string) string {
	info, err := os.Stat(node)
	if err != nil {
		return ""
	}
	key := nodeKey{path: node, dir: dir, size: info.Size(), modified: info.ModTime()}
	nodeVersions.Lock()
	known, ok := nodeVersions.known[key]
	nodeVersions.Unlock()
	if ok && time.Since(known.readAt) < nodeVersionMaxAge {
		return known.version
	}
	ctx, cancel := context.WithTimeout(ctx, nodeVersionTimeout)
	defer cancel()
	cmd := execabs.CommandContext(ctx, node, "--version")
	cmd.Dir, cmd.Env = dir, env
	cmd.WaitDelay = time.Second
	out, err := output(cmd)
	version := strings.TrimPrefix(strings.TrimSpace(out), "v")
	if err != nil || version == "" {
		return ""
	}
	nodeVersions.Lock()
	defer nodeVersions.Unlock()
	if len(nodeVersions.known) >= nodeVersionLimit {
		clear(nodeVersions.known)
	}
	nodeVersions.known[key] = nodeVersion{version: version, readAt: time.Now()}
	return version
}

func output(cmd *exec.Cmd) (string, error) {
	data, err := cmd.Output()
	return string(data), err
}
