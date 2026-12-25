package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const toolArtifactReadMaxResultBytes int64 = 128 << 10

func toolArtifactDescriptors() []toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDToolArtifactRead,
		"tool_artifact_read",
		"Tool Artifact Read",
		"Read a retained tool-result page in the caller workspace or User scope of its profile. "+
			`Set encoding to "text" to read the page as text. Continue at next_offset until eof.`,
		toolArtifactReadInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDBootstrap, toolspkg.ToolsetIDToolArtifacts},
		[]string{catalogToolsKey, "artifacts", "results"},
		[]string{"read full tool result", "page oversized result"},
	)
	descriptor.SetMaxResultBytes(toolArtifactReadMaxResultBytes)
	return []toolspkg.Descriptor{descriptor}
}

// pageEncodingDescription documents the encoding input of each tool that pages retained bytes.
const pageEncodingDescription = "text returns UTF-8 text in the text field and ends at a complete character. " +
	"base64 returns the exact bytes in data_base64. Omitted uses base64."

const toolArtifactReadInputSchema = `{
	"type":"object",
	"required":["artifact_uri"],
	"properties":{
		"artifact_uri":{"type":"string","minLength":1},
		"offset":{"type":"integer","minimum":0},
		"limit":{"type":"integer","minimum":1,"maximum":65536},
		"encoding":{"type":"string","enum":["text","base64"],"description":"` + pageEncodingDescription + `"}
	},
	"additionalProperties":false
}`
