package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/session"
)

type instanceReportSessionWriter interface {
	PublishInstanceReport(context.Context, string, session.InstanceReportEvent) (int64, error)
}

type instanceReportEventWriter struct {
	suppress func(context.Context, agentinstance.Report) (bool, error)
	sessions instanceReportSessionWriter
	project  func(context.Context, string, *agentinstance.Report) error
}

var _ agentinstance.ReportEventWriter = instanceReportEventWriter{}

func (w instanceReportEventWriter) Publish(
	ctx context.Context,
	sessionID string,
	report agentinstance.Report,
) (int64, error) {
	payload := report.Payload
	if w.project != nil {
		if err := w.project(ctx, report.InstanceID, &report); err != nil {
			return 0, err
		}
	}
	var suppress bool
	if w.suppress != nil && report.EventSessionID == "" {
		var err error
		suppress, err = w.suppress(ctx, report)
		if err != nil {
			return 0, err
		}
	}
	return w.sessions.PublishInstanceReport(
		ctx,
		sessionID,
		session.InstanceReportEvent{
			WritesDone: report.ToolCalls.WritesDone, WritesMaybe: report.ToolCalls.WritesMaybe,
			Republished:          report.EventSessionID != "",
			ID:                   report.ID,
			InstanceID:           report.InstanceID,
			Kind:                 report.Kind,
			Payload:              payload,
			NotificationPayload:  report.Payload,
			SuppressNotification: suppress,
			CreatedAt:            report.CreatedAt,
		},
	)
}
