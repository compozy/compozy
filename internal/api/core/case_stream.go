package core

import (
	"time"

	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) StreamCases(c *gin.Context) {
	access, ok := h.caseAccess(c)
	if !ok {
		return
	}
	service := h.caseService()
	changes, err := service.Changes(c.Request.Context(), access)
	if err != nil {
		h.caseError(c, err)
		return
	}
	writer, closeStream, ok := h.prepareEventStream(c)
	if !ok {
		return
	}
	defer closeStream()
	if err := WriteSSEComment(writer, "case stream ready"); err != nil {
		h.logSSEWriteFailure(caseChangedEvent, err)
		return
	}
	revisions := map[string]int64{}
	for _, change := range changes {
		revisions[change.CaseID] = change.Revision
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case <-ticker.C:
			// The stream is open, so a lost access only ends it: an error body would corrupt the frames.
			var denied func()
			access, denied = h.resolveCaseAccess(c)
			if denied != nil {
				return
			}
			changes, err = service.Changes(c.Request.Context(), access)
			if err != nil {
				h.logSSEWriteFailure(caseChangedEvent, err)
				return
			}
			current := map[string]int64{}
			for _, change := range changes {
				current[change.CaseID] = change.Revision
				if revision, seen := revisions[change.CaseID]; seen && revision == change.Revision {
					continue
				}
				if err := WriteSSE(writer, SSEMessage{Name: caseChangedEvent, Data: change}); err != nil {
					h.logSSEWriteFailure(caseChangedEvent, err)
					return
				}
			}
			revisions = current
		}
	}
}
