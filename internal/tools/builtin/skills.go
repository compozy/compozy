package builtin

import (
	"encoding/json"
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	skillsSkillsKey = "skills"
)

const (
	skillsCatalogKey = "catalog"
)

var skillTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		skillDescriptor(nativeDescriptor(
			toolspkg.ToolIDSkillList,
			"skill_list",
			"Skill List",
			"List skills with source origin through the existing skill registry.",
			skillListInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDCatalog},
			[]string{skillsSkillsKey, skillsCatalogKey},
			[]string{"available skills", "skill registry"},
		), skillCatalogOutputSchema),
		skillDescriptor(nativeDescriptor(
			toolspkg.ToolIDSkillSearch,
			"skill_search",
			"Skill Search",
			"Search skills with source origin through the existing skill registry.",
			skillSearchInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDCatalog},
			[]string{skillsSkillsKey, skillsCatalogKey},
			[]string{"find skills", "skill registry search"},
		), skillCatalogOutputSchema),
		skillDescriptor(nativeDescriptor(
			toolspkg.ToolIDSkillView,
			"skill_view",
			"Skill View",
			"Read one skill body or resource, its outline, or one section, with source origin and exposure health.",
			skillViewInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDCatalog},
			[]string{skillsSkillsKey, skillsCatalogKey, "content"},
			[]string{"skill body", "skill instructions"},
		), skillViewOutputSchema),
	}
})

func skillDescriptors() []toolspkg.Descriptor {
	descriptors := make([]toolspkg.Descriptor, 0, len(skillTools()))
	for _, descriptor := range skillTools() {
		if descriptor.ID == toolspkg.ToolIDSkillList || descriptor.ID == toolspkg.ToolIDSkillSearch {
			descriptor = withResultViews(descriptor, skillCatalogCompactSchema, string(descriptor.OutputSchema))
		}
		descriptors = append(descriptors, cloneDescriptor(descriptor))
	}
	return descriptors
}

func skillDescriptor(descriptor toolspkg.Descriptor, outputSchema string) toolspkg.Descriptor {
	descriptor.OutputSchema = json.RawMessage(outputSchema)
	return descriptor
}

const skillListInputSchema = `{
	"type":"object",
	"properties":{
		"workspace":{"type":"string"},
		"limit":{"type":"integer"}
	},
	"additionalProperties":false
}`

const skillSearchInputSchema = `{
	"type":"object",
	"required":["query"],
	"properties":{
		"query":{"type":"string"},
		"workspace":{"type":"string"},
		"limit":{"type":"integer"}
	},
	"additionalProperties":false
}`

const skillViewInputSchema = `{
	"type":"object",
	"properties":{
		"name":{"type":"string","description":"Skill name. Provide exactly one of name or command_id."},
		"command_id":{
			"type":"string",
			"description":"Source-qualified session command id. Provide exactly one of command_id or name."
		},
		"workspace":{"type":"string"},
		"file":{
			"type":"string",
			"description":"Skill-relative resource path exactly as listed by the skill, for example references/terminal.md."
		},
		"section":{
			"type":"string",
			"description":
				"Heading of the document. Returns this heading with its text and subsections instead of the complete document."
		},
		"outline":{
			"type":"boolean",
			"description":
				"Returns the headings of the document and their sizes in bytes, without the text. Do not combine with section."
		}
	},
	"not":{"required":["name","command_id"]},
	"additionalProperties":false
}`

const skillCatalogOutputSchema = `{
	"type":"object",
	"required":["skills"],
	"properties":{
		"skills":{
			"type":"array",
			"items":{
				"type":"object",
				"required":["name","source","origin","owner_scope"],
				"properties":{
					"name":{"type":"string"},
					"source":{"type":"string"},
					"origin":{"type":"string"},
					"owner_scope":{"type":"string","enum":["user","workspace","profile","workspace_profile"]},
					"owner_id":{"type":"string"}
				}
			}
		}
	},
	"additionalProperties":false
}`

const skillViewOutputSchema = `{
	"type":"object",
	"required":["skill"],
	"properties":{
		"skill":{
			"type":"object",
			"required":["name","source","origin","owner_scope","exposures"],
			"properties":{
				"name":{"type":"string"},
				"source":{"type":"string"},
				"command_source":{
					"type":"object",
					"description":"Exact source identity of the skill command; present when the skill is read by command_id.",
					"required":["kind","scope"],
					"properties":{
						"kind":{"type":"string"},
						"id":{"type":"string"},
						"key":{"type":"string"},
						"scope":{"type":"string"},
						"origin":{"type":"string"}
					}
				},
				"origin":{"type":"string"},
				"owner_scope":{"type":"string","enum":["user","workspace","profile","workspace_profile"]},
				"owner_id":{"type":"string"},
				"exposures":{
					"type":"array",
					"items":{
						"type":"object",
						"required":["target","path","status"],
						"properties":{
							"target":{"type":"string"},
							"path":{"type":"string"},
							"status":{"type":"string","enum":["healthy","missing","broken","foreign_conflict"]}
						}
					}
				}
			}
		},
		"content":{
			"type":"string",
			"description":"Complete document, or the requested section. Absent when outline is true."
		},
		"section":{"type":"string","description":"The requested section heading."},
		"outline":{
			"type":"array",
			"description":"Headings in document order. Present only when outline is true.",
			"items":{
				"type":"object",
				"required":["level","heading","bytes"],
				"properties":{
					"level":{"type":"integer"},
					"heading":{"type":"string"},
					"bytes":{"type":"integer","description":"Size of the heading with its text and subsections."}
				},
				"additionalProperties":false
			}
		},
		"command_id":{"type":"string"},
		"file":{"type":"string"}
	},
	"additionalProperties":false
}`
