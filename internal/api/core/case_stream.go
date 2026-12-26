package core

import (
	"time"

	"github.com/gin-gonic/gin"
)

// caseStreamAccessInterval bounds how long a stream with nothing to send trusts its last access decision.
// Each decision about another workspace leaves an audit record, so the stream asks again only before it
// sends a frame, or after this time. A new grant can miss the changes of that time: the next one arrives.
const caseStreamAccessInterval = 30 * time.Second

func (h *BaseHandlers) StreamCases(c *gin.Context) {
	access, ok := h.caseAccess(c)
	if !ok {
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
	keepAlive := newSSEKeepAlive()
	defer keepAlive.Stop()
	for {
		select {
		case <-keepAlive.C:
			if err := WriteSSEComment(writer, sessionStreamKeepAliveComment); err != nil {
				return
			}
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case <-ticker.C:
			changes, next, err := service.Changes(c.Request.Context(), access, position)
			if err != nil {
				h.logSSEWriteFailure(caseChangedEvent, err)
				return
			}
			if len(changes) == 0 && time.Since(checked) < caseStreamAccessInterval {
				position = next
				continue
			}
			checked = time.Now()
			// The stream is open, so a lost access only ends it: an error body would corrupt the frames.
			fresh, denied := h.resolveCaseAccess(c)
			if denied != nil {
				return
			}
			access = fresh
			changes, next, err = service.Changes(c.Request.Context(), access, position)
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
