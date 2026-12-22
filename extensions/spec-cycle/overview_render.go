package speccycle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"github.com/compozy/compozy/internal/fileutil"
	sdk "github.com/compozy/compozy/sdk/go"
)

type OverviewResult struct {
	Path     string   `json:"path"`
	Stale    []string `json:"stale"`
	Warnings []string `json:"warnings"`
}
type overviewInput struct {
	SpecDir         string `json:"spec_dir"`
	SummaryReviewed bool   `json:"summary_reviewed,omitempty"`
}
type overviewStamp struct {
	Summary string            `json:"summary"`
	Sources map[string]string `json:"sources"`
}

var overviewStampPattern = regexp.MustCompile(`<meta\s+name="spec-cycle-stamp"\s+content="([^"]*)"`)

func (p *provider) renderOverviewTool(ctx context.Context, req sdk.ToolRequest[overviewInput]) (sdk.ToolResult, error) {
	if req.TrustedWorkspace == nil || req.TrustedWorkspace.ID == "" || req.SessionID == "" {
		return sdk.EmptyResult(), sdk.NewInvalidParamsError("A workspace session is required", nil)
	}
	result, err := RenderOverview(ctx, req.TrustedWorkspace.Root, req.Input.SpecDir, req.Input.SummaryReviewed)
	if err != nil {
		return sdk.EmptyResult(), err
	}
	return sdk.StructuredResult(result)
}

// RenderOverview creates the approval page from the authored summary and source documents.
func RenderOverview(ctx context.Context, workspaceRoot, specDir string, summaryReviewed bool) (OverviewResult, error) {
	result := OverviewResult{Stale: []string{}, Warnings: []string{}}
	_, dir, err := resolveSpecDirectory(ctx, workspaceRoot, specDir)
	if err != nil {
		return result, err
	}
	summary, _, err := fileutil.ReadRegularFile(filepath.Join(dir, "_overview.md"))
	if err != nil {
		return result, fmt.Errorf("read overview: %w", err)
	}
	docs, err := overviewDocuments(dir)
	if err != nil {
		return result, err
	}
	facts, ids := collectOverviewFacts(dir, docs)
	page, err := parseOverview(summary, docs, facts, ids)
	if err != nil {
		return result, err
	}
	result.Path = filepath.Join(dir, "_overview.html")
	stamp := overviewStamp{Summary: overviewHash(summary), Sources: make(map[string]string)}
	for name, data := range docs {
		stamp.Sources[name] = overviewHash(data)
	}
	oldData, oldInfo, readErr := fileutil.ReadRegularFile(result.Path)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return result, fmt.Errorf("read previous overview: %w", readErr)
	}
	match := overviewStampPattern.FindSubmatch(oldData)
	var previous overviewStamp
	stampDecoded := false
	if len(match) == 2 {
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(string(match[1]))
		if decodeErr == nil {
			stampDecoded = json.Unmarshal(decoded, &previous) == nil
		}
	}
	if oldInfo != nil && !summaryReviewed && (!stampDecoded || !validOverviewStamp(previous)) {
		return result, fmt.Errorf(
			"The existing overview stamp is invalid. Compare the summary with the spec, then call again with summary_reviewed: true",
		)
	}
	if !summaryReviewed && previous.Summary == stamp.Summary && previous.Sources != nil {
		changed := make(map[string]bool)
		for name, hash := range stamp.Sources {
			if previous.Sources[name] != hash {
				changed[name] = true
			}
		}
		for name := range previous.Sources {
			if _, ok := stamp.Sources[name]; !ok {
				changed[name] = true
			}
		}
		for name := range changed {
			result.Stale = append(result.Stale, name)
		}
		slices.Sort(result.Stale)
		stamp = previous
	}
	encoded, err := json.Marshal(stamp)
	if err != nil {
		return result, fmt.Errorf("encode overview stamp: %w", err)
	}
	page.Stamp = base64.RawURLEncoding.EncodeToString(encoded)
	page.Stale = result.Stale
	if !facts.PlanOK {
		result.Warnings = append(result.Warnings, "The slice plan is missing or incomplete")
	}
	if _, ok := docs["_tests.md"]; !ok {
		result.Warnings = append(result.Warnings, "The test document is missing or unreadable")
	}
	var output bytes.Buffer
	if err := overview.Render(&output, panelCatalog(), page); err != nil {
		return result, fmt.Errorf("render overview: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	mode := os.FileMode(0o644)
	if info, statErr := os.Lstat(result.Path); statErr == nil {
		if !info.Mode().IsRegular() {
			return result, fmt.Errorf("overview output must be a regular file")
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return result, fmt.Errorf("read overview permissions: %w", statErr)
	}
	if err := fileutil.AtomicWriteFile(result.Path, output.Bytes(), mode); err != nil {
		return result, fmt.Errorf("write overview: %w", err)
	}
	return result, nil
}
func overviewHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func validOverviewStamp(stamp overviewStamp) bool {
	if len(stamp.Summary) != 64 || stamp.Sources == nil {
		return false
	}
	for _, hash := range appendOverviewHashes(stamp) {
		if len(hash) != 64 {
			return false
		}
		for _, r := range hash {
			if !strings.ContainsRune("0123456789abcdef", r) {
				return false
			}
		}
	}
	return true
}
func appendOverviewHashes(stamp overviewStamp) []string {
	hashes := []string{stamp.Summary}
	for _, hash := range stamp.Sources {
		hashes = append(hashes, hash)
	}
	return hashes
}
