package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

func toolSummaries(views []toolspkg.ToolView) contract.ToolSummariesResponse {
	rows := make([]contract.ToolSummary, len(views))
	for index := range views {
		view := &views[index]
		d := &view.Descriptor
		rows[index] = contract.ToolSummary{
			Descriptor: contract.ToolSummaryDescriptor{
				ToolID: d.ID, Access: string(toolspkg.AccessOf(*d)), CheckInWritable: d.CheckInWritable(),
				DisplayTitle: d.Presentation().DisplayTitle,
				Backend:      contract.ToolBackendRefPayload{Kind: d.Backend.Kind, MCPServer: d.Backend.MCPServer},
				Source:       contract.ToolSourceRefPayload{Kind: d.Source.Kind, Owner: d.Source.Owner},
			},
			Availability: toolAvailabilityPayload(view.Availability),
			Decision: contract.ToolSummaryDecision{
				Callable:    view.Decision.Callable,
				ReasonCodes: view.Decision.ReasonCodes,
			},
		}
	}
	return contract.ToolSummariesResponse{Tools: rows, Count: len(rows), Total: len(rows)}
}

// Hash only the visible projection. A policy change can affect one caller but leave the registry unchanged.
func (h *BaseHandlers) writeToolList(c *gin.Context, views []toolspkg.ToolView, summary bool) {
	var body []byte
	var err error
	contentType := "application/json; charset=utf-8"
	if summary {
		contentType = contract.ToolSummaryMediaType
		body, err = json.Marshal(toolSummaries(views))
	} else {
		body, err = json.Marshal(
			contract.ToolsResponse{Tools: ToolPayloadsFromViews(views), Count: len(views), Total: len(views)},
		)
	}
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
	c.Header("ETag", tag)
	c.Header("Cache-Control", "private, no-cache")
	if thumbnailMatches(c.GetHeader("If-None-Match"), tag) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, contentType, body)
}
