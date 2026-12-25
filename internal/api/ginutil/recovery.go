package ginutil

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/gin-gonic/gin"
)

const maxPanicStackBytes = 8 << 10

var errHandlerPanic = errors.New("handler panic")

// Recovery replaces the recovery of Gin, which writes the raw request to stderr and hides http.ErrAbortHandler from
// net/http. A panic gets one error line without request data. A reply that already started ends as a closed
// connection, so that the client does not accept a cut body as complete.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		defer func() {
			value := recover()
			if value == nil {
				return
			}
			if err, ok := value.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				requestNotesFor(c).aborted = true
				panic(http.ErrAbortHandler)
			}
			logger.ErrorContext(
				c.Request.Context(), "api: handler panic",
				"method", c.Request.Method,
				"path", c.FullPath(),
				"panic", diagnostics.RedactAndBound(fmt.Sprint(value), maxRequestErrorBytes),
				"stack", diagnostics.RedactAndBound(string(debug.Stack()), maxPanicStackBytes),
			)
			RecordFailure(c, http.StatusInternalServerError, errHandlerPanic)
			if c.Writer.Written() {
				requestNotesFor(c).aborted = true
				panic(http.ErrAbortHandler)
			}
			c.AbortWithStatus(http.StatusInternalServerError)
		}()
		c.Next()
	}
}
