package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type instanceReportRepositoryProvider interface {
	InstanceReports() *globaldb.InstanceReportRepo
}

func sweepInstanceReports(ctx context.Context, state *bootState) error {
	provider, ok := state.registry.(instanceReportRepositoryProvider)
	if !ok {
		return nil
	}
	writer, ok := state.sessions.(instanceReportSessionWriter)
	if !ok {
		return nil
	}
	writerAdapter := instanceReportEventWriter{sessions: writer}
	if state.agentInstances != nil {
		writerAdapter.project = state.agentInstances.ProjectReport
		writerAdapter.suppress = state.agentInstances.SuppressProposalNotification
	}
	publisher := agentinstance.ReportPublisher{
		Store:     provider.InstanceReports(),
		Writer:    writerAdapter,
		BatchSize: 100,
	}
	var goalErr error
	if svc, ok := state.deps.Loops.(*daemonLoopAPIService); ok {
		goalErr = svc.recoverInstanceGoals(ctx)
	}
	return errors.Join(goalErr, publisher.Sweep(ctx))
}
