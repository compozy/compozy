package skills

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/skillscan"
	yaml "gopkg.in/yaml.v3"
)

const (
	loaderVersionKey = "version"
	skillAgentKind   = "agent"
)

const skillFileName = skillscan.SkillFileName

var (
	// ErrInvalidDefinition reports malformed or incomplete SKILL.md metadata.
	ErrInvalidDefinition = errors.New("skills: invalid definition")
	errSkillNameRequired = errors.New("skills: skill name is required")
)

var allowedFrontmatterFields = map[string]struct{}{
	"name":                     {},
	"description":              {},
	loaderVersionKey:           {},
	"metadata":                 {},
	"license":                  {},
	"compatibility":            {},
	"allowed-tools":            {},
	"when_to_use":              {},
	"argument-hint":            {},
	"arguments":                {},
	"disable-model-invocation": {},
	"user-invocable":           {},
	"disallowed-tools":         {},
	"model":                    {},
	"effort":                   {},
	"context":                  {},
	skillAgentKind:             {},
	"background":               {},
	"hooks":                    {},
	"paths":                    {},
	"shell":                    {},
	"aliases":                  {},
}

// ParseSkillFile reads and parses a SKILL.md file from disk.
//
// The loader fills parsed metadata plus canonical file locations. The skill
// body is intentionally not retained on the returned Skill; callers must use
// ReadSkillContent when they need the full instructions.
func ParseSkillFile(path string) (*Skill, error) {
	skill, _, err := parseSkillFileDocument(path)
	return skill, err
}

// ParseSkillFileWithSource reads and parses a skill file from disk while
// preserving the caller-selected source tier for downstream precedence and hook
// metadata handling.
func ParseSkillFileWithSource(path string, source SkillSource) (*Skill, error) {
	absPath, content, err := readSkillFile(path)
	if err != nil {
		return nil, err
	}

	skill, _, err := parseSkillDocument(absPath, filepath.Dir(absPath), content, source)
	if err != nil {
		return nil, err
	}
	if err := mergeSkillMCPSidecarFile(filepath.Dir(absPath), skill); err != nil {
		return nil, fmt.Errorf("skills: parse %q MCP JSON: %w", absPath, err)
	}
	return skill, nil
}

// ReadSkillContent reads and returns the markdown body from a SKILL.md file.
func ReadSkillContent(path string) (string, error) {
	_, body, err := parseSkillFileDocument(path)
	if err != nil {
		return "", err
	}
	return body, nil
}

func parseSkillFileDocument(path string) (*Skill, string, error) {
	absPath, content, err := readSkillFile(path)
	if err != nil {
		return nil, "", err
	}

	skill, body, err := parseSkillDocument(absPath, filepath.Dir(absPath), content, 0)
	if err != nil {
		return nil, "", err
	}
	if err := mergeSkillMCPSidecarFile(filepath.Dir(absPath), skill); err != nil {
		return nil, "", fmt.Errorf("skills: parse %q MCP JSON: %w", absPath, err)
	}

	return skill, body, nil
}

func readSkillFile(path string) (string, []byte, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", nil, fmt.Errorf("skills: resolve path %q: %w", path, err)
	}
	if err := ensurePathWithinRoot(filepath.Dir(absPath), absPath); err != nil {
		return "", nil, err
	}

	content, err := os.ReadFile(absPath)
	if err != nil {
		return "", nil, fmt.Errorf("skills: read %q: %w", absPath, err)
	}

	return absPath, content, nil
}

func parseSkillDocument(filePath string, dir string, content []byte, source SkillSource) (*Skill, string, error) {
	meta, body, err := parseSkillContent(content, filePath)
	if err != nil {
		return nil, "", fmt.Errorf("skills: parse %q: %w: %w", filePath, ErrInvalidDefinition, err)
	}
	if meta.Name == "" {
		return nil, "", fmt.Errorf(
			"skills: parse %q: %w: %w",
			filePath,
			ErrInvalidDefinition,
			errSkillNameRequired,
		)
	}

	skill := &Skill{
		DefinitionSHA256: compozyconfig.ProjectFileDigest(content),
		Meta:             meta,
		Source:           source,
		Dir:              dir,
		FilePath:         filePath,
		Enabled:          true,
		Activation:       SkillActivation{Active: true},
		bodyLine:         1 + bytes.Count(content, []byte("\n")) - strings.Count(body, "\n"),
	}
	if err := parseCompozyMetadata(skill); err != nil {
		return nil, "", fmt.Errorf("skills: parse %q metadata.compozy: %w", filePath, err)
	}
	refreshSkillHookDecls(skill)
	if skill.Meta.Description == "" {
		slog.Warn("skills: parsed skill without description", "path", filePath, "name", skill.Meta.Name)
	}

	return skill, body, nil
}

func scanDirectoryWithSnapshots(dir string) ([]string, map[string]filesnap.Snapshot, error) {
	result, err := skillscan.ScanDirectory(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("skills: scan directory %q: %w", dir, err)
	}
	return result.Paths, result.Snapshots, nil
}

func decodeSkillMeta(frontmatter string, paths ...string) (SkillMeta, error) {
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(frontmatter), &document); err != nil {
		return SkillMeta{}, err
	}

	warnUnknownFields(&document, paths...)

	var meta SkillMeta
	if err := document.Decode(&meta); err != nil {
		return SkillMeta{}, err
	}

	meta.AllowedTools = decodeAllowedTools(&document)
	meta.Name = strings.TrimSpace(meta.Name)
	meta.Description = strings.TrimSpace(meta.Description)
	meta.Version = strings.TrimSpace(meta.Version)

	return meta, nil
}

// allowed-tools was previously ignored. Preserve support for skills supplying unsupported shapes.
func decodeAllowedTools(document *yaml.Node) []string {
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	fields := document.Content[0].Content
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i].Value != "allowed-tools" {
			continue
		}
		value := fields[i+1]
		if value.Kind == yaml.ScalarNode && value.ShortTag() == "!!str" {
			return strings.Fields(value.Value)
		}
		if value.Kind == yaml.SequenceNode {
			var patterns []string
			for _, node := range value.Content {
				if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" {
					patterns = append(patterns, strings.TrimSpace(node.Value))
				}
			}
			return patterns
		}
		return nil
	}
	return nil
}
