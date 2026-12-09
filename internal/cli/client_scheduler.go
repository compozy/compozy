package cli

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
)

func (c *daemonClient) SchedulerStatus(ctx context.Context) (SchedulerStatusRecord, error) {
	var response contract.SchedulerStatusResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/scheduler", nil, nil, &response); err != nil {
		return SchedulerStatusRecord{}, err
	}
	return response.Scheduler, nil
}

func (c *daemonClient) PauseScheduler(
	ctx context.Context,
	request SchedulerPauseRequest,
) (SchedulerStatusRecord, error) {
	var response contract.SchedulerStatusResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/scheduler/pause", nil, request, &response); err != nil {
		return SchedulerStatusRecord{}, err
	}
	return response.Scheduler, nil
}

func (c *daemonClient) ResumeScheduler(
	ctx context.Context,
	request SchedulerResumeRequest,
) (SchedulerStatusRecord, error) {
	var response contract.SchedulerStatusResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/scheduler/resume", nil, request, &response); err != nil {
		return SchedulerStatusRecord{}, err
	}
	return response.Scheduler, nil
}

func (c *daemonClient) DrainScheduler(
	ctx context.Context,
	request SchedulerDrainRequest,
) (SchedulerDrainRecord, error) {
	var response contract.SchedulerDrainResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/scheduler/drain", nil, request, &response); err != nil {
		return SchedulerDrainRecord{}, err
	}
	return response, nil
}
