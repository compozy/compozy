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

var overviewPublication = make(chan struct{}, 1)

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
	select {
	case overviewPublication <- struct{}{}:
		defer func() { <-overviewPublication }()
	case <-ctx.Done():
		return result, fmt.Errorf("wait for overview publication: %w", ctx.Err())
	}
	if err := ctx.Err(); err != nil {
		return result, fmt.Errorf("start overview: %w", err)
	}
	_, dir, err := resolveSpecDirectory(ctx, workspaceRoot, specDir)
	if err != nil {
		return result, fmt.Errorf("resolve overview directory: %w", err)
	}
	summary, summaryInfo, err := fileutil.ReadRegularFile(filepath.Join(dir, "_overview.md"))
	if err != nil {
		return result, fmt.Errorf("read overview: %w", err)
	}
	docs, mode, err := overviewDocuments(ctx, dir)
	if err != nil {
		return result, fmt.Errorf("load overview sources: %w", err)
	}
	mode &= summaryInfo.Mode().Perm()
	facts, ids := collectOverviewFacts(dir, docs)
	page, err := parseOverview(summary, docs, facts, ids)
	if err != nil {
		return result, err
	}
	result.Path = filepath.Join(dir, "_overview.html")
	stamp, stale, err := prepareOverviewStamp(ctx, result.Path, summary, docs, summaryReviewed)
	if err != nil {
		return result, fmt.Errorf("prepare overview stamp: %w", err)
	}
	result.Stale = stale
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
	if len(facts.MissingTestSlices) > 0 {
		result.Warnings = append(
			result.Warnings,
			"List test IDs or none for slices "+strings.Join(facts.MissingTestSlices, ", "),
		)
	}
	if len(facts.UnlinkedIDs) > 0 {
		result.Warnings = append(
			result.Warnings,
			"Assign these tests to slices: "+strings.Join(facts.UnlinkedIDs, ", "),
		)
	}
	err = writeOverviewPage(ctx, result.Path, page, mode)
	if errors.Is(err, fileutil.ErrPublishedNotDurable) {
		// The new page is in place, so an error would make the author think that the old page is still there.
		result.Warnings = append(result.Warnings, "The page is published, but the disk did not confirm the write")
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("publish overview: %w", err)
	}
	return result, nil
}

func writeOverviewPage(ctx context.Context, path string, page *overview.Page, mode os.FileMode) error {
	var output bytes.Buffer
	if err := overview.Render(&output, overviewCatalog(), page); err != nil {
		return fmt.Errorf("render overview: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("publish overview canceled: %w", err)
	}
	if info, statErr := os.Lstat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("overview output must be a regular file")
		}
		mode &= info.Mode().Perm()
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("read overview permissions: %w", statErr)
	}
	// The page and its sources can have different groups, so a partial grant is not portable.
	if mode&0o044 != 0o044 {
		mode = 0o600
	}
	if err := fileutil.AtomicWriteFile(path, output.Bytes(), mode); err != nil {
		return fmt.Errorf("write overview: %w", err)
	}
	return nil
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

func prepareOverviewStamp(
	ctx context.Context,
	path string,
	summary []byte,
	docs map[string][]byte,
	summaryReviewed bool,
) (
	overviewStamp, []string, error,
) {
	stale := []string{}
	stamp := overviewStamp{Summary: overviewHash(summary), Sources: make(map[string]string)}
	for name, data := range docs {
		stamp.Sources[name] = overviewHash(data)
	}
	if err := ctx.Err(); err != nil {
		return stamp, nil, fmt.Errorf("read previous overview: %w", err)
	}
	oldData, oldInfo, readErr := fileutil.ReadRegularFile(path)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return stamp, nil, fmt.Errorf("read previous overview: %w", readErr)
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
		return stamp, nil, fmt.Errorf(
			"the existing overview stamp is invalid. Compare the summary with the spec, " +
				"then call again with summary_reviewed: true",
		)
	}
	if !summaryReviewed && previous.Summary == stamp.Summary && previous.Sources != nil {
		stale = changedOverviewSources(stamp.Sources, previous.Sources)
		stamp = previous
	}
	return stamp, stale, nil
}

func changedOverviewSources(current, previous map[string]string) []string {
	stale := []string{}
	changed := make(map[string]bool)
	for name, hash := range current {
		if previous[name] != hash {
			changed[name] = true
		}
	}
	for name := range previous {
		if _, ok := current[name]; !ok {
			changed[name] = true
		}
	}
	for name := range changed {
		stale = append(stale, name)
	}
	slices.Sort(stale)
	return stale
}

func resolveSpecDirectory(ctx context.Context, root, dir string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(dir) {
		return "", "", sdk.NewInvalidParamsError("Use an absolute spec directory in the workspace", nil)
	}
	resolvedRoot, resolvedDir, err := fileutil.ResolveExistingPathWithinRoot(root, dir)
	if err != nil {
		return "", "", sdk.NewInvalidParamsError("Use an existing spec directory in the workspace", nil)
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	info, err := os.Stat(resolvedDir)
	if err != nil || !info.IsDir() {
		return "", "", sdk.NewInvalidParamsError("The spec path must be a directory", nil)
	}
	return resolvedRoot, resolvedDir, nil
}
