package core

import (
	"time"

	"github.com/gin-gonic/gin"
)

// caseStreamAccessInterval bounds how long an idle stream trusts its last access decision. Each decision
// about another workspace leaves an audit record, so an idle stream does not ask every second.
const caseStreamAccessInterval = 30 * time.Second

func (h *BaseHandlers) StreamCases(c *gin.Context) {
	if _, ok := h.caseAccess(c); !ok {
		return
	}
	service := h.caseService()
	position, err := service.ChangeHead(c.Request.Context())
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
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	checked := time.Now()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case <-ticker.C:
			head, err := service.ChangeHead(c.Request.Context())
			if err != nil {
				h.logSSEWriteFailure(caseChangedEvent, err)
				return
			}
			if head == position && time.Since(checked) < caseStreamAccessInterval {
				continue
			}
			checked = time.Now()
			// The stream is open, so a lost access only ends it: an error body would corrupt the frames.
			access, denied := h.resolveCaseAccess(c)
			if denied != nil {
				return
			}
			changes, next, err := service.Changes(c.Request.Context(), access, position)
			if err != nil {
				h.logSSEWriteFailure(caseChangedEvent, err)
				return
			}
			for _, change := range changes {
				if err := WriteSSE(writer, SSEMessage{Name: caseChangedEvent, Data: change}); err != nil {
					h.logSSEWriteFailure(caseChangedEvent, err)
					return
				}
			}
			position = next
		}
	}
}
