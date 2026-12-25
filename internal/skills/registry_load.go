package skills

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/skillscan"
)

func (r *Registry) loadGlobalSkills(
	ctx context.Context,
	disabledSkills []string,
	cfg RegistryConfig,
) (map[string]*Skill, map[string]filesnap.Snapshot, []SkillDiagnostic, []*Skill, error) {
	scans, snapshots, err := r.scanConfiguredGlobalRoots(ctx, cfg.GlobalSkillRoots)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	skills, diagnostics, candidates, err := r.parseGlobalSkills(ctx, disabledSkills, cfg, scans)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return skills, snapshots, diagnostics, candidates, nil
}

func (r *Registry) parseGlobalSkills(
	ctx context.Context,
	disabledSkills []string,
	cfg RegistryConfig,
	scans []configuredRootScan,
) (map[string]*Skill, []SkillDiagnostic, []*Skill, error) {
	skills := make(map[string]*Skill)
	diagnostics := make([]SkillDiagnostic, 0)
	candidates := make([]*Skill, 0)

	if err := r.loadBundledSkills(ctx, cfg.BundledFS, skills, disabledSkills, &diagnostics, &candidates); err != nil {
		return nil, nil, nil, err
	}
	selected := selectedRootPaths(scans)
	for index, scan := range scans {
		if err := r.loadRootSkillPaths(
			ctx, selected[index], scan.spec, skills, disabledSkills, &diagnostics, &candidates,
		); err != nil {
			return nil, nil, nil, err
		}
	}
	protectBundledRuntimeSkillMap(skills, bundledRuntimeSkillsFromCandidates(candidates))

	return skills, diagnostics, candidates, nil
}

type configuredRootScan struct {
	spec   compozyconfig.SkillRootSpec
	result skillscan.DirectoryResult
}

// Include sidecars when checking whether skill decoding is necessary.
func (r *Registry) scanConfiguredGlobalRoots(
	ctx context.Context,
	roots []compozyconfig.SkillRootSpec,
) ([]configuredRootScan, map[string]filesnap.Snapshot, error) {
	trustedRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		trustedRoots = append(trustedRoots, root.Dir)
	}
	snapshots := make(map[string]filesnap.Snapshot)
	scans := make([]configuredRootScan, 0, len(roots))
	for _, root := range roots {
		if err := checkRegistryContext(ctx); err != nil {
			return nil, nil, err
		}
		result, err := skillscan.ScanDirectoryWithin(root.Dir, trustedRoots)
		if err != nil {
			return nil, nil, fmt.Errorf("skills: scan configured root %q: %w", root.Dir, err)
		}
		if err := r.emitSkillScanEvents(ctx, root, result.Stats); err != nil {
			return nil, nil, err
		}
		maps.Copy(snapshots, result.Snapshots)
		recordSidecarSnapshots(result.Paths, snapshots)
		scans = append(scans, configuredRootScan{spec: root, result: result})
	}
	return scans, snapshots, nil
}

func selectedRootPaths(scans []configuredRootScan) map[int][]string {
	type selection struct {
		index             int
		path              string
		firstLevelSymlink bool
	}

	selected := make(map[int][]string, len(scans))
	winners := make(map[string]selection)
	for index, v := range slices.Backward(scans) {
		for _, path := range v.result.Paths {
			realPath := v.result.RealPaths[path]
			candidate := selection{
				index:             index,
				path:              path,
				firstLevelSymlink: pathUsesFirstLevelSymlink(v.spec.Dir, path),
			}
			winner, exists := winners[realPath]
			if exists && (!winner.firstLevelSymlink || candidate.firstLevelSymlink) {
				continue
			}
			winners[realPath] = candidate
		}
	}
	for _, winner := range winners {
		selected[winner.index] = append(selected[winner.index], winner.path)
	}
	for index := range scans {
		slices.Sort(selected[index])
	}
	return selected
}

func pathUsesFirstLevelSymlink(root string, skillPath string) bool {
	relative, err := filepath.Rel(root, skillPath)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	first, _, _ := strings.Cut(relative, string(filepath.Separator))
	info, err := os.Lstat(filepath.Join(root, first))
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func (r *Registry) loadRootSkillPaths(
	ctx context.Context,
	paths []string,
	root compozyconfig.SkillRootSpec,
	dst map[string]*Skill,
	disabledSkills []string,
	diagnostics *[]SkillDiagnostic,
	candidates *[]*Skill,
) error {
	for _, skillPath := range paths {
		if err := checkRegistryContext(ctx); err != nil {
			return err
		}
		skill, scan, err := r.parseSkillFile(skillPath)
		if err != nil {
			appendSkillDiagnostic(diagnostics, skillDefinitionFailedDiagnostic(skillPath, root.SourceSlug, err))
			continue
		}
		if err := r.assignRootAndProvenance(skill, root); err != nil {
			appendSkillDiagnostic(diagnostics, skillDefinitionFailedDiagnostic(skillPath, root.SourceSlug, err))
			continue
		}
		if !r.processSkillWithDiagnostics(dst, skill, scan.warnings(skill), disabledSkills, diagnostics) {
			continue
		}
		*candidates = append(*candidates, cloneSkill(skill))
	}
	return nil
}

func (r *Registry) loadWorkspaceSkills(
	ctx context.Context,
	paths []workspaceSkillPath,
	disabledSkills []string,
) (map[string]*Skill, []SkillDiagnostic, []*Skill, error) {
	skills := make(map[string]*Skill)
	diagnostics := make([]SkillDiagnostic, 0)
	candidates := make([]*Skill, 0, len(paths))

	for _, path := range paths {
		if err := checkRegistryContext(ctx); err != nil {
			return nil, nil, nil, err
		}

		skill, scan, err := r.parseSkillFile(path.filePath)
		if err != nil {
			diagnostics = append(
				diagnostics,
				skillDefinitionFailedDiagnostic(path.filePath, path.root.SourceSlug, err),
			)
			continue
		}
		if err := r.assignRootAndProvenance(skill, path.root); err != nil {
			diagnostics = append(
				diagnostics,
				skillDefinitionFailedDiagnostic(path.filePath, path.root.SourceSlug, err),
			)
			continue
		}
		if !r.processSkillWithDiagnostics(skills, skill, scan.warnings(skill), disabledSkills, &diagnostics) {
			continue
		}
		candidates = append(candidates, cloneSkill(skill))
	}

	return skills, diagnostics, candidates, nil
}

func (r *Registry) loadBundledSkills(
	ctx context.Context,
	bundledFS fs.FS,
	dst map[string]*Skill,
	disabledSkills []string,
	diagnostics *[]SkillDiagnostic,
	candidates *[]*Skill,
) error {
	if bundledFS == nil {
		return nil
	}

	paths, err := scanBundledFS(bundledFS)
	if err != nil {
		return err
	}

	for _, skillPath := range paths {
		if err := checkRegistryContext(ctx); err != nil {
			return err
		}

		skill, _, err := parseBundledSkillDocument(bundledFS, skillPath)
		if err != nil {
			appendSkillDiagnostic(diagnostics, skillDefinitionFailedDiagnostic(skillPath, registryBundledKey, err))
			continue
		}
		if !r.processSkillWithDiagnostics(dst, skill, nil, disabledSkills, diagnostics) {
			continue
		}
		*candidates = append(*candidates, cloneSkill(skill))
	}

	return nil
}

func (r *Registry) processSkill(dst map[string]*Skill, skill *Skill, content string, disabledSkills []string) bool {
	return r.processSkillWithDiagnostics(dst, skill, VerifySkillContent(skill, content), disabledSkills, nil)
}

func (r *Registry) processSkillWithDiagnostics(
	dst map[string]*Skill,
	skill *Skill,
	warnings []Warning,
	disabledSkills []string,
	diagnostics *[]SkillDiagnostic,
) bool {
	r.applyDisabled(skill, disabledSkills)

	verifyErr := r.verifyMarketplaceSkill(skill)
	if skill.Source == SourceBundled {
		warnings = nil
	}
	r.logVerificationWarnings(skill, warnings)
	if verifyErr != nil {
		appendSkillDiagnostic(diagnostics, skillVerificationFailedDiagnostic(skill, verifyErr, warnings))
		return false
	}
	if hasCriticalWarning(warnings) {
		appendSkillDiagnostic(diagnostics, skillVerificationFailedDiagnostic(skill, nil, warnings))
		return false
	}

	skill.Diagnostics.VerificationStatus = verificationStatusForWarnings(warnings)
	skill.Diagnostics.Warnings = cloneWarnings(warnings)
	r.overlaySkill(dst, skill)
	return true
}

func (r *Registry) assignSourceAndProvenance(skill *Skill, source SkillSource) error {
	if skill == nil {
		return errors.New("skills: skill is required")
	}

	skill.Source = source
	return assignMarketplaceProvenance(skill)
}

func (r *Registry) assignRootAndProvenance(skill *Skill, root compozyconfig.SkillRootSpec) error {
	assignSkillRoot(skill, root)
	return assignMarketplaceProvenance(skill)
}

func assignMarketplaceProvenance(skill *Skill) error {
	if skill == nil {
		return errors.New("skills: skill is required")
	}
	if skill.Source != SourceUser {
		refreshSkillHookDecls(skill)
		return nil
	}
	hasSidecar, err := HasSidecar(skill.Dir)
	if err != nil {
		return err
	}
	if !hasSidecar {
		refreshSkillHookDecls(skill)
		return nil
	}
	provenance, err := ReadSidecar(skill.Dir)
	if err != nil {
		return err
	}
	skill.Source = SourceMarketplace
	skill.Provenance = provenance
	skill.InstalledFrom = strings.TrimSpace(provenance.Slug)
	refreshSkillHookDecls(skill)
	return nil
}

func (r *Registry) verifyMarketplaceSkill(skill *Skill) error {
	if skill == nil || skill.Source != SourceMarketplace || skill.Provenance == nil {
		return nil
	}

	err := VerifyHash(skill.Dir, skill.Provenance)
	if err == nil {
		return nil
	}

	if mismatch, ok := errors.AsType[*HashMismatchError](err); ok {
		r.logger.Warn(
			"skills: marketplace skill hash mismatch",
			"skill_name", skill.Meta.Name,
			"expected_hash", mismatch.ExpectedHash,
			"actual_hash", mismatch.ActualHash,
			"path", skill.FilePath,
		)
		return err
	}

	r.logger.Warn(
		"skills: marketplace skill hash verification failed",
		"skill_name", skill.Meta.Name,
		"path", skill.FilePath,
		"error", err,
	)

	return err
}
