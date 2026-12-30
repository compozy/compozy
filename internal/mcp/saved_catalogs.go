package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/redact"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const savedCatalogFormat = 1

type catalogIdentity struct {
	Profile   string         `json:"profile"`
	Workspace string         `json:"workspace"`
	Server    string         `json:"server"`
	Target    mcpauth.Target `json:"credential_target"`
}

type catalogBinding struct {
	identity   catalogIdentity
	definition string
	material   []byte
}

type savedCatalog struct {
	Format     int             `json:"format"`
	Identity   catalogIdentity `json:"identity"`
	Definition string          `json:"definition_digest"`
	Salt       string          `json:"material_salt"`
	Material   string          `json:"material_digest"`
	Protocol   string          `json:"protocol_version"`
	ListedAt   time.Time       `json:"listed_at"`
	Tools      []*mcpsdk.Tool  `json:"tools"`
}

// SavedCatalogs owns disposable MCP listings for one locked daemon home.
type SavedCatalogs struct {
	dir     string
	logger  *slog.Logger
	held    *redact.SecretHold
	mu      sync.Mutex
	refused map[string]bool
	warned  map[string]catalogRefusal
	closed  bool
	stop    chan struct{}
	done    chan struct{}
	remove  func(string) error
	rename  func(string, string) error
	decode  func([]byte, catalogBinding) (*savedCatalog, string)
}

func NewSavedCatalogs(home string, logger *slog.Logger) (*SavedCatalogs, error) {
	if home == "" {
		return nil, errors.New("mcp: catalog home is required")
	}
	dir := filepath.Join(home, "cache", "mcp-catalogs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, errors.New("mcp: invalid catalog directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	c := &SavedCatalogs{
		dir:     dir,
		logger:  logger,
		refused: make(map[string]bool),
		warned:  make(map[string]catalogRefusal),
		remove:  os.Remove,
		rename:  os.Rename,
		decode:  decodeCatalog,
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	marker := filepath.Join(dir, "clean")
	info, err := os.Lstat(marker)
	clean := err == nil && info.Mode().IsRegular() && info.Size() == 0
	if err := c.remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	c.held = redact.HoldRegisteredSecrets()
	c.sweep(!clean, false)
	go c.run()
	return c, nil
}

// CredentialsLoaded checks files against secrets that the daemon registered after acquiring its home lock.
func (c *SavedCatalogs) CredentialsLoaded() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed && c.held.Dirty() {
		c.sweep(false, false)
	}
}

func (c *SavedCatalogs) run() {
	defer close(c.done)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
			c.mu.Lock()
			if c.held.Dirty() || len(c.refused) != 0 {
				c.sweep(false, false)
			}
			c.mu.Unlock()
		}
	}
}

func (c *SavedCatalogs) Close(_ context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	close(c.stop)
	c.mu.Unlock()
	<-c.done
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.sweep(false, true) {
		return nil
	}
	return os.WriteFile(filepath.Join(c.dir, "clean"), nil, 0600)
}

type catalogRefusal struct {
	reason string
	rule   string
	list   [sha256.Size]byte
}

func (c *SavedCatalogs) ignore(path, server, reason string, data []byte) {
	c.warn(path, server, data, c.held.Snapshot(), catalogRefusal{reason: reason, rule: reason})
}

// Only the tool list identifies a repeat. Each save generates a new salt and timestamp.
func (c *SavedCatalogs) warn(
	path, server string,
	data []byte,
	snapshot *redact.SecretSnapshot,
	refusal catalogRefusal,
) {
	var entry struct {
		Identity catalogIdentity   `json:"identity"`
		Tools    []json.RawMessage `json:"tools"`
	}
	if len(data) > 0 && json.Unmarshal(data, &entry) == nil && entry.Tools != nil {
		if server == "" && path == c.path(entry.Identity) {
			server = entry.Identity.Server
		}
		// Compare complete entries only on refusal. Equal names can have different metadata.
		slices.SortFunc(entry.Tools, func(a, b json.RawMessage) int { return bytes.Compare(a, b) })
		if ordered, err := json.Marshal(entry.Tools); err == nil {
			data = ordered
		}
	}
	// The first rule and the digest must use the same order. Keep the original rule for an unsafe binding.
	if refusal.reason == "secret" && len(entry.Tools) > 1 {
		if rule, err := snapshot.MCPMetadataRule(data); err == nil && rule != "" {
			refusal.rule = rule
		}
	}
	refusal.list = sha256.Sum256(data)
	if c.warned[path] == refusal {
		return
	}
	c.warned[path] = refusal
	switch {
	case server == "":
		server = "unknown"
	case snapshot.MCPMetadataString(server) != server || snapshot.ExactBinaryString(server) != server ||
		redactMCPDiagnosticString(server) != server:
		server = redact.Marker
	}
	c.logger.Warn("mcp_catalog.cache_ignored", "server", server, "reason", refusal.reason, "rule", refusal.rule)
}

func (c *SavedCatalogs) delete(path, server string) {
	if err := c.remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		if !c.refused[path] {
			c.ignore(path, server, "delete_failed", nil)
		}
		c.refused[path] = true
	} else {
		delete(c.refused, path)
		if c.warned[path].reason == "delete_failed" {
			delete(c.warned, path)
		}
	}
}

func (c *SavedCatalogs) sweep(discard, final bool) bool {
	files, err := os.ReadDir(c.dir)
	if err != nil {
		c.ignore(c.dir, "", "read_directory", nil)
		if final {
			c.held.Sweep(true)
		}
		// Keep all registrations for the next sweep. Unread files cannot be trusted.
		c.refused[c.dir] = true
		return false
	}
	discard = discard || c.refused[c.dir]
	delete(c.refused, c.dir)
	delete(c.warned, c.dir)
	snapshot := c.held.Sweep(final)
	for _, file := range files {
		path := filepath.Join(c.dir, file.Name())
		if discard || c.refused[path] || !strings.HasSuffix(file.Name(), ".json") {
			c.delete(path, "")
			continue
		}
		data, reason := readCatalogBytes(path)
		if reason != "" {
			c.ignore(path, "", reason, data)
			c.delete(path, "")
		} else if c.unsafeCatalog(path, "", snapshot, data) {
			c.delete(path, "")
		}
	}
	return len(c.refused) == 0
}

func (c *SavedCatalogs) unsafeCatalog(path, server string, snapshot *redact.SecretSnapshot, data []byte) bool {
	rule, err := snapshot.MCPMetadataRule(data)
	if err != nil {
		c.ignore(path, server, "invalid_json", data)
		return true
	}
	if rule == "" {
		return false
	}
	c.warn(path, server, data, snapshot, catalogRefusal{reason: "secret", rule: rule})
	return true
}

func (c *SavedCatalogs) deleteTarget(target mcpauth.Target) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	files, err := os.ReadDir(c.dir)
	if err != nil {
		c.refused[c.dir] = true
		c.ignore(c.dir, "", "read_directory", nil)
		return
	}
	for _, file := range files {
		path := filepath.Join(c.dir, file.Name())
		data, reason := readCatalogBytes(path)
		var entry struct {
			Identity catalogIdentity `json:"identity"`
		}
		if reason != "" || json.Unmarshal(data, &entry) != nil || entry.Identity.Target == target {
			c.delete(path, "")
		}
	}
}

func (c *SavedCatalogs) path(identity catalogIdentity) string {
	data, err := json.Marshal(identity)
	if err != nil {
		return ""
	}
	return filepath.Join(c.dir, fmt.Sprintf("%x.json", sha256.Sum256(data)))
}

func (b catalogBinding) digest(salt []byte) string {
	h := sha256.New()
	_, _ = h.Write(salt)
	_, _ = h.Write(b.material)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *SavedCatalogs) save(binding catalogBinding, protocol string, raw []*mcpsdk.Tool) {
	path := c.path(binding.identity)
	server := binding.identity.Server
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.refused[path] || c.refused[c.dir] {
		return
	}
	var salt [32]byte
	if _, err := rand.Read(salt[:]); err != nil {
		c.ignore(path, server, "salt", nil)
		return
	}
	if raw == nil {
		raw = []*mcpsdk.Tool{}
	}
	entry := savedCatalog{
		Format:     savedCatalogFormat,
		Identity:   binding.identity,
		Definition: binding.definition,
		Salt: hex.EncodeToString(
			salt[:],
		),
		Material: binding.digest(salt[:]),
		Protocol: protocol,
		ListedAt: time.Now().UTC(),
		Tools:    raw,
	}
	data, err := json.Marshal(entry)
	if err != nil || len(data) > int(mcpTransportResponseBodySize) {
		c.ignore(path, server, "encode", data)
		return
	}
	if c.unsafeCatalog(path, server, c.held.Snapshot(), data) {
		c.delete(path, server)
		return
	}
	tmp, err := os.CreateTemp(c.dir, ".listing-*")
	if err != nil {
		c.ignore(path, server, "create", data)
		return
	}
	_, err = tmp.Write(data)
	if errors.Join(err, tmp.Close()) != nil || c.rename(tmp.Name(), path) != nil {
		c.ignore(path, server, "write", data)
		c.delete(tmp.Name(), server)
		return
	}
	if c.unsafeCatalog(path, server, c.held.Snapshot(), data) {
		c.delete(path, server)
		return
	}
	delete(c.warned, path)
}

func readCatalogBytes(path string) ([]byte, string) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "missing"
	}
	if err != nil {
		return nil, "stat"
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		return nil, "permissions"
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "open"
	}
	data, err := io.ReadAll(io.LimitReader(file, mcpTransportResponseBodySize+1))
	if errors.Join(err, file.Close()) != nil || int64(len(data)) > mcpTransportResponseBodySize {
		return nil, "read"
	}
	return data, ""
}

func decodeCatalog(data []byte, binding catalogBinding) (*savedCatalog, string) {
	var entry savedCatalog
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if !json.Valid(data) || decoder.Decode(&entry) != nil {
		return nil, "invalid_json"
	}
	if entry.Format != savedCatalogFormat {
		return nil, "format"
	}
	if entry.Identity != binding.identity {
		return nil, "identity"
	}
	if entry.Definition != binding.definition {
		return nil, "definition_digest"
	}
	salt, err := hex.DecodeString(entry.Salt)
	if err != nil || len(salt) != 32 || entry.Material != binding.digest(salt) {
		return nil, "material_digest"
	}
	if entry.ListedAt.IsZero() || entry.Protocol == "" || entry.Tools == nil {
		return nil, "invalid_catalog"
	}
	return &entry, ""
}

// A credential change may run during file IO. Recheck both the grant and the file under the locks.
func (c *SavedCatalogs) load(
	binding catalogBinding,
	epoch mcpauth.CredentialEpoch,
	publish func(*savedCatalog) bool,
) bool {
	path := c.path(binding.identity)
	server := binding.identity.Server
	data, reason := readCatalogBytes(path)
	if reason == "missing" {
		return false
	}
	readReason := reason
	var entry *savedCatalog
	if reason == "" {
		entry, reason = c.decode(data, binding)
	}
	unlock, current := epoch.LockCurrent()
	if !current {
		return false
	}
	defer unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.refused[path] || c.refused[c.dir] {
		return false
	}
	now, currentReason := readCatalogBytes(path)
	if currentReason != readReason || !bytes.Equal(data, now) {
		return false
	}
	if reason != "" {
		c.ignore(path, server, reason, data)
		c.delete(path, server)
		return false
	}
	if c.unsafeCatalog(path, server, c.held.Snapshot(), data) {
		return false
	}
	if !publish(entry) {
		c.ignore(path, server, "invalid_tools", data)
		c.delete(path, server)
		return false
	}
	delete(c.warned, path)
	return true
}
