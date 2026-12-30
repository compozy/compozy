package remotehost

import (
	"context"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

var (
	hostedCloudFailed = RemoteDiagnosis{
		"hosted_cloud_unavailable", "Compozy Cloud did not set up the hosted route. The host retries automatically.",
	}
	hostedDownloadFailed = RemoteDiagnosis{
		"hosted_connector_download_failed",
		"The download of the hosted route connector failed. The host retries automatically.",
	}
	hostedConnectorFailed = RemoteDiagnosis{
		"hosted_connector_start_failed", "The hosted route connector could not start. The host retries automatically.",
	}
	hostedConnectorStopped = RemoteDiagnosis{
		"hosted_connector_stopped", "The hosted route connector stopped. The host starts it again.",
	}
	hostedConnectorTimeout = RemoteDiagnosis{
		"hosted_connector_timeout",
		"The hosted route connector did not reach Cloudflare. The host retries automatically.",
	}
	hostedPortBlocked = RemoteDiagnosis{
		"hosted_port_blocked", "Hosted route can't reach Cloudflare (port 7844 blocked)",
	}
	hostedTLSFailed = RemoteDiagnosis{"hosted_route_tls_failed", remoteproto.HostedTLSFailureMessage}
	hostedDNSFailed = RemoteDiagnosis{
		"hosted_dns_failed", "The host could not resolve the assigned hostname. The host retries automatically.",
	}
	hostedNotServed = RemoteDiagnosis{
		"hosted_descriptor_missing", "Hosted route did not return this computer's descriptor over HTTPS.",
	}
)

func hostedStatus(state string, diagnosis RemoteDiagnosis) HostedStatus {
	return HostedStatus{Enabled: true, State: state, Diagnosis: diagnosis.Message, DiagnosisCode: diagnosis.Code}
}

func (s HostedStatus) diagnosis() RemoteDiagnosis {
	return RemoteDiagnosis{Code: s.DiagnosisCode, Message: s.Diagnosis}
}

// report logs each state of the hosted route one time. It ignores the start of another attempt, so a route that keeps
// failing for the same reason does not fill the log.
func (h *hostedRun) report(ctx context.Context, state string, diagnosis RemoteDiagnosis, attrs ...any) {
	key := state + ":" + diagnosis.Code
	if state == hostedStateStarting || key == h.reported {
		return
	}
	level := slog.LevelInfo
	if state == hostedStateRetrying {
		level = slog.LevelWarn
	}
	now := time.Now()
	attrs = append([]any{stateField, state}, attrs...)
	if diagnosis.Code != "" {
		attrs = append(attrs, "code", diagnosis.Code)
	}
	if !h.reportedAt.IsZero() {
		attrs = append(attrs, "after", now.Sub(h.reportedAt).Round(time.Millisecond))
	}
	h.logger.Log(ctx, level, "Hosted route state changed", attrs...)
	h.reported, h.reportedAt = key, now
}
