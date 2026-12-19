package cli

import (
	"io/fs"

	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/skills"
)

func listSkillResources(skill *skills.Skill, bundledFS fs.FS) ([]string, error) {
	if skill == nil {
		return nil, cliErrorf("skill is required")
	}

	resources := make([]string, 0)
	switch skill.Source {
	case skills.SourceBundled:
		if bundledFS == nil {
			return nil, cliErrorf("bundled skills filesystem is required")
		}

		root := strings.TrimSpace(skill.Dir)
		if root == "" {
			return []string{}, nil
		}

		err := fs.WalkDir(bundledFS, root, func(resourcePath string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}

			relative := strings.TrimPrefix(resourcePath, root+"/")
			if resourcePath == root {
				relative = skillMarkdownFileName
			}
			if relative == skillMarkdownFileName {
				return nil
			}

			resources = append(resources, relative)
			return nil
		})
		if err != nil {
			return nil, wrapCLIError("cli: list bundled skill resources for %q", err, skill.Meta.Name)
		}
	default:
		root := strings.TrimSpace(skill.Dir)
		if root == "" {
			return []string{}, nil
		}

		err := filepath.WalkDir(root, func(resourcePath string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}

			relative, err := filepath.Rel(root, resourcePath)
			if err != nil {
				return err
			}
			if filepath.Clean(relative) == skillMarkdownFileName {
				return nil
			}

			resources = append(resources, filepath.ToSlash(relative))
			return nil
		})
		if err != nil {
			return nil, wrapCLIError("cli: list skill resources for %q", err, skill.Meta.Name)
		}
	}

	slices.Sort(resources)
	return resources, nil
}

func readSkillResource(skill *skills.Skill, bundledFS fs.FS, relativePath string) (string, error) {
	if skill == nil {
		return "", cliErrorf("skill is required")
	}

	switch skill.Source {
	case skills.SourceBundled:
		if bundledFS == nil {
			return "", cliErrorf("bundled skills filesystem is required")
		}

		cleanPath, err := cleanBundledSkillRelativePath(relativePath)
		if err != nil {
			return "", err
		}
		root := strings.TrimSpace(skill.Dir)
		if root == "" {
			return "", cliErrorf("skill directory is required")
		}

		content, err := fs.ReadFile(bundledFS, path.Join(root, cleanPath))
		if err != nil {
			return "", wrapCLIError("cli: read bundled skill file %q", err, cleanPath)
		}
		return string(content), nil
	default:
		cleanPath, err := cleanFilesystemSkillRelativePath(relativePath)
		if err != nil {
			return "", err
		}

		root := strings.TrimSpace(skill.Dir)
		if root == "" {
			return "", cliErrorf("skill directory is required")
		}

		targetPath := filepath.Join(root, cleanPath)
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return "", wrapCLIError("cli: resolve skill directory %q", err, root)
		}
		resolvedRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil {
			return "", wrapCLIError("cli: resolve skill directory %q", err, absRoot)
		}
		absTarget, err := filepath.Abs(targetPath)
		if err != nil {
			return "", wrapCLIError("cli: resolve skill file %q", err, targetPath)
		}
		resolvedTarget, err := filepath.EvalSymlinks(absTarget)
		if err != nil {
			return "", wrapCLIError("cli: resolve skill file %q", err, absTarget)
		}

		relativeToRoot, err := filepath.Rel(resolvedRoot, resolvedTarget)
		if err != nil {
			return "", wrapCLIError("cli: resolve skill file %q within %q", err, resolvedTarget, resolvedRoot)
		}
		if relativeToRoot == ".." || strings.HasPrefix(relativeToRoot, ".."+string(filepath.Separator)) {
			return "", cliErrorf("skill file path must stay within the skill directory")
		}

		content, err := os.ReadFile(resolvedTarget)
		if err != nil {
			return "", wrapCLIError("cli: read skill file %q", err, cleanPath)
		}
		return string(content), nil
	}
}

func cleanBundledSkillRelativePath(relativePath string) (string, error) {
	cleaned := path.Clean(strings.TrimSpace(strings.ReplaceAll(relativePath, "\\", "/")))
	switch {
	case cleaned == ".", cleaned == "":
		return "", cliErrorf("skill file path is required")
	case strings.HasPrefix(cleaned, "/"):
		return "", cliErrorf("skill file path must be relative")
	case cleaned == "..", strings.HasPrefix(cleaned, "../"):
		return "", cliErrorf("skill file path must stay within the skill directory")
	default:
		return cleaned, nil
	}
}

func cleanFilesystemSkillRelativePath(relativePath string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(relativePath))
	switch {
	case cleaned == ".", cleaned == "":
		return "", cliErrorf("skill file path is required")
	case filepath.IsAbs(cleaned):
		return "", cliErrorf("skill file path must be relative")
	case cleaned == "..", strings.HasPrefix(cleaned, ".."+string(filepath.Separator)):
		return "", cliErrorf("skill file path must stay within the skill directory")
	default:
		return cleaned, nil
	}
}

func renderSkillXML(skill *skills.Skill, content string, resources []string) (string, error) {
	if skill == nil {
		return "", cliErrorf("skill is required")
	}

	var builder strings.Builder
	builder.WriteString(`<skill_content name="`)
	builder.WriteString(skillXMLAttributeReplacer.Replace(skill.Meta.Name))
	builder.WriteString(`">`)
	builder.WriteString("\n")
	builder.WriteString(skillXMLTextReplacer.Replace(content))
	if !strings.HasSuffix(content, "\n") {
		builder.WriteString("\n")
	}
	builder.WriteString("\n<skill_resources>\n")
	for _, resource := range resources {
		builder.WriteString("  <file>")
		builder.WriteString(skillXMLTextReplacer.Replace(resource))
		builder.WriteString("</file>\n")
	}
	builder.WriteString("</skill_resources>\n")
	builder.WriteString("</skill_content>")
	return builder.String(), nil
}
