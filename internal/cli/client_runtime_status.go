package cli

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

const daemonDrainPath = "/api/drain"

func (c *daemonClient) Status(ctx context.Context) (StatusRecord, error) {
	var response StatusRecord
	if err := c.doJSON(ctx, http.MethodGet, "/api/status", nil, nil, &response); err != nil {
		return StatusRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) Doctor(ctx context.Context, query DoctorQuery) (DoctorRecord, error) {
	var response DoctorRecord
	if err := c.doJSON(ctx, http.MethodGet, "/api/doctor", doctorQueryValues(query), nil, &response); err != nil {
		return DoctorRecord{}, err
	}
	return response, nil
}

func doctorQueryValues(query DoctorQuery) url.Values {
	values := url.Values{}
	for _, value := range query.Only {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values.Add("only", trimmed)
		}
	}
	for _, value := range query.Exclude {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values.Add("exclude", trimmed)
		}
	}
	if query.Quiet {
		values.Set("quiet", "true")
	}
	return values
}

func (c *daemonClient) DaemonStatus(ctx context.Context) (DaemonStatus, error) {
	status, err := c.Status(ctx)
	if err != nil {
		return DaemonStatus{}, err
	}
	return status.Daemon, nil
}

func (c *daemonClient) Drain(ctx context.Context, owner string) (DrainStatusRecord, error) {
	return c.updateDrainState(ctx, daemonDrainPath, owner)
}

func (c *daemonClient) Undrain(ctx context.Context, owner string) (DrainStatusRecord, error) {
	return c.updateDrainState(ctx, "/api/undrain", owner)
}

func (c *daemonClient) GetDrainStatus(ctx context.Context) (DrainStatusRecord, error) {
	var response DrainStatusRecord
	if err := c.doJSON(ctx, http.MethodGet, daemonDrainPath, nil, nil, &response); err != nil {
		return DrainStatusRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) updateDrainState(
	ctx context.Context, path string, owner string,
) (status DrainStatusRecord, err error) {
	options := clientReaderRequest{
		Method: http.MethodPost, Path: path, Client: c.httpClient, Credentials: clientAgentCredentials(ctx),
	}
	if owner != "" {
		options.Headers = http.Header{contract.DrainOwnerHeader: {owner}}
	}
	response, err := c.doRequestWithReaderAndClient(ctx, options)
	if err != nil {
		return DrainStatusRecord{}, err
	}
	defer mergeResponseBodyCloseError(&err, response, http.MethodPost, path)
	if err := c.decodeJSONResponse(ctx, http.MethodPost, path, response, &status); err != nil {
		return DrainStatusRecord{}, err
	}
	return status, nil
}
