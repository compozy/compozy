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

type nodeProbe struct {
	done     chan struct{}
	version  string
	canceled bool
}

type nodeVersionCache struct {
	mu      sync.Mutex
	known   map[nodeKey]nodeVersion
	pending map[nodeKey]*nodeProbe
}

func newNodeVersionCache() *nodeVersionCache {
	return &nodeVersionCache{known: make(map[nodeKey]nodeVersion), pending: make(map[nodeKey]*nodeProbe)}
}

var nodeVersions = newNodeVersionCache()

// NodeVersion returns the version of a Node executable. An empty result means
// that the version is unknown. A shim can lag by nodeVersionMaxAge.
func NodeVersion(ctx context.Context, node, dir string, env []string) string {
	info, err := os.Stat(node)
	if err != nil {
		return ""
	}
	key := nodeKey{path: node, dir: dir, size: info.Size(), modified: info.ModTime()}
	return nodeVersions.get(ctx, key, func() string {
		ctx, cancel := context.WithTimeout(ctx, nodeVersionTimeout)
		defer cancel()
		cmd := execabs.CommandContext(ctx, node, "--version")
		cmd.Dir, cmd.Env = dir, env
		cmd.WaitDelay = time.Second
		out, err := output(cmd)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(strings.TrimSpace(out), "v")
	})
}

func (c *nodeVersionCache) get(ctx context.Context, key nodeKey, read func() string) string {
	for ctx.Err() == nil {
		c.mu.Lock()
		if known, ok := c.known[key]; ok && time.Since(known.readAt) < nodeVersionMaxAge {
			c.mu.Unlock()
			return known.version
		}
		if probe := c.pending[key]; probe != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return ""
			case <-probe.done:
				if probe.canceled {
					continue
				}
				return probe.version
			}
		}
		probe := &nodeProbe{done: make(chan struct{})}
		c.pending[key] = probe
		c.mu.Unlock()

		probe.version = read()
		probe.canceled = probe.version == "" && ctx.Err() != nil
		c.mu.Lock()
		if probe.version != "" {
			if len(c.known) >= nodeVersionLimit {
				clear(c.known)
			}
			c.known[key] = nodeVersion{version: probe.version, readAt: time.Now()}
		}
		delete(c.pending, key)
		close(probe.done)
		c.mu.Unlock()
		return probe.version
	}
	return ""
}

func output(cmd *exec.Cmd) (string, error) {
	data, err := cmd.Output()
	return string(data), err
}
