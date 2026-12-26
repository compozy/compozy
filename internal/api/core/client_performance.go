package core

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/gin-gonic/gin"
)

const clientPerformanceBodyLimit = 16 << 10

// ClientPerformanceHandler shares a fixed budget across all windows on this daemon.
// Separate budgets prevent frame bursts from suppressing desktop samples.
func (h *BaseHandlers) ClientPerformanceHandler() gin.HandlerFunc {
	limiter := ingress.NewRateLimiter(6, time.Minute, nil)
	return func(c *gin.Context) {
		var batch contract.ClientPerformanceRequest
		data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, clientPerformanceBodyLimit))
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			RespondError(c, http.StatusRequestEntityTooLarge, ErrRequestBodyTooLarge, false)
			return
		}
		if err != nil || c.ContentType() != gin.MIMEJSON ||
			!decodePerformanceBatch(data, &batch) {
			c.JSON(
				http.StatusBadRequest,
				contract.ErrorPayload{Code: cmdPaletteInvalidRequestError, Error: "Invalid client performance batch."},
			)
			return
		}
		source := "web"
		if len(batch.Processes) > 0 {
			source = "desktop"
		}
		if ok, _ := limiter.Allow("client_performance", source); !ok {
			c.JSON(
				http.StatusTooManyRequests,
				contract.ErrorPayload{Code: "rate_limited", Error: "Client performance limit reached."},
			)
			return
		}
		ctx := c.Request.Context()
		for _, sample := range batch.Timings {
			h.Logger.InfoContext(ctx, "client timing", "kind", sample.Kind,
				"route", sample.Route, "source", sample.Source, "duration_ms", sample.DurationMS,
				"script_ms", *sample.ScriptMS, "layout_ms", *sample.LayoutMS)
			telemetry.RecordClientTiming(
				ctx,
				sample.Kind,
				sample.Route,
				sample.Source,
				time.Duration(sample.DurationMS)*time.Millisecond,
			)
		}
		for _, sample := range batch.Processes {
			h.Logger.InfoContext(ctx, "desktop process", "process_type", sample.ProcessType,
				"cpu_percent", *sample.CPUPercent, "memory_bytes", *sample.MemoryBytes)
			telemetry.RecordDesktopProcess(ctx, sample.ProcessType, *sample.CPUPercent, *sample.MemoryBytes)
		}
		c.Status(http.StatusNoContent)
	}
}

func decodePerformanceBatch(data []byte, batch *contract.ClientPerformanceRequest) bool {
	// Count keys before decoding slices. An extra null field still violates the one-family contract.
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || len(fields) != 1 {
		return false
	}
	strict := json.RejectUnknownMembers(true)
	if raw, ok := fields["processes"]; ok {
		return json.Unmarshal(raw, &batch.Processes, strict) == nil && validDesktopSamples(batch.Processes)
	}
	raw, ok := fields["timings"]
	if !ok || json.Unmarshal(raw, &batch.Timings, strict) != nil {
		return false
	}
	if len(batch.Timings) == 0 || len(batch.Timings) > contract.MaxClientTimings {
		return false
	}
	for _, s := range batch.Timings {
		if !telemetry.ValidClientTiming(s.Kind, s.Route, s.Source) || s.DurationMS < 1 ||
			s.DurationMS > contract.MaxClientDurationMS ||
			!validTimingPart(s.ScriptMS, s.DurationMS) ||
			!validTimingPart(s.LayoutMS, s.DurationMS) {
			return false
		}
	}
	return true
}

func validTimingPart(part *int, duration int) bool {
	return part != nil && *part >= 0 && *part <= duration
}

func validDesktopSamples(samples []contract.DesktopProcessSample) bool {
	if len(samples) == 0 || len(samples) > contract.MaxDesktopProcesses {
		return false
	}
	for _, s := range samples {
		if !telemetry.ValidDesktopProcess(s.ProcessType) || s.CPUPercent == nil || *s.CPUPercent < 0 ||
			*s.CPUPercent > contract.MaxDesktopCPUPercent || s.MemoryBytes == nil || *s.MemoryBytes < 0 ||
			*s.MemoryBytes > contract.MaxDesktopMemoryBytes {
			return false
		}
	}
	return true
}
