package telemetry

import (
	"context"
	"maps"
	"slices"
	"time"

	"go.opentelemetry.io/otel/metric"
)

// Admit only static TanStack route templates. New pages use "other" until registered.
var clientRoutes = newValueSet(
	"/", "/activity", "/agents", "/agents/$name", "/agents/$name/$page", "/agents/$name/sessions/$id",
	"/agents/$name/settings", "/automations", "/automations/jobs/$jobId", "/automations/triggers/$triggerId",
	"/browser", "/browser/$tabId", "/browser/journal", "/cases", "/cases/$id", "/design-system", "/files",
	"/files/$workspaceId", "/loop-runs", "/loop-runs/$runId", "/loop-runs/$runId/diff", "/loops",
	"/loops/$name", "/loops/$name/configure", "/loops/$name/editor", "/loops/$name/run", "/marketplace",
	"/marketplace/$entryId", "/marketplace/categories/$category", "/marketplace/installed", "/new-tab",
	"/quiet-heartbeats", "/session/$id", "/sessions", "/settings", "/settings/account",
	"/settings/appearance", "/settings/attention", "/settings/automation", "/settings/browser",
	"/settings/computers", "/settings/defaults", "/settings/desktop-apps", "/settings/extensions",
	"/settings/gateway", "/settings/general", "/settings/hooks", "/settings/labels", "/settings/layouts",
	"/settings/marketplace", "/settings/mcp", "/settings/observability", "/settings/palette", "/settings/profiles",
	"/settings/provider-usage", "/settings/providers", "/settings/roles", "/settings/shortcuts",
	"/settings/skills", "/settings/terminal", "/sign-in", "/tasks", "/tasks/$", "/terminal",
	"/terminal/$terminalId", "/usage", "/vault", "other",
)

var (
	interactionSources = newValueSet("pointer", "keyboard", ValueOther)
	frameSources       = newValueSet("event-listener", "user-callback", "resolve-promise", "reject-promise",
		"classic-script", "module-script", "layout", ValueOther)
	desktopProcessTypes = newValueSet(
		"browser",
		"renderer",
		"gpu",
		"utility",
		"sandbox",
		"zygote",
		"plugin",
		ValueOther,
	)
)

// The API schema and the sanitizer share the same value lists.
func ClientRoutes() []string { return slices.Sorted(maps.Keys(clientRoutes)) }
func ClientSources() []string {
	sources := maps.Clone(interactionSources)
	maps.Copy(sources, frameSources)
	return slices.Sorted(maps.Keys(sources))
}
func DesktopProcessTypes() []string { return slices.Sorted(maps.Keys(desktopProcessTypes)) }

// ValidClientTiming restricts both log fields and metric dimensions before recording.
func ValidClientTiming(kind, route, source string) bool {
	if !clientRoutes.has(route) {
		return false
	}
	switch kind {
	case "interaction":
		return interactionSources.has(source)
	case "long_frame":
		return frameSources.has(source)
	default:
		return false
	}
}

func ValidDesktopProcess(processType string) bool { return desktopProcessTypes.has(processType) }

func RecordClientTiming(ctx context.Context, kind, route, source string, duration time.Duration) {
	if !ValidClientTiming(kind, route, source) {
		return
	}
	name := MetricClientInteractionDuration
	if kind == "long_frame" {
		name = MetricClientLongFrameDuration
	}
	if histogram, ok := DurationHistogram(ctx, ScopeHTTP, name); ok {
		histogram.Record(ctx, duration.Seconds(),
			metric.WithAttributes(AttrClientRoute.String(route), AttrClientSource.String(source)))
	}
}

// Histograms preserve each process sample even when several renderers share a label.
func RecordDesktopProcess(ctx context.Context, processType string, cpuPercent float64, memoryBytes int64) {
	if !ValidDesktopProcess(processType) {
		return
	}
	meter := Meter(ScopeHTTP)
	labels := metric.WithAttributes(AttrDesktopProcessType.String(processType))
	cpu, err := meter.Float64Histogram(MetricDesktopProcessCPU, metric.WithUnit("%"),
		metric.WithExplicitBucketBoundaries(0, 0.1, 0.5, 1, 2, 5, 10, 20, 40, 60, 80, 100, 200, 400))
	if err == nil {
		cpu.Record(ctx, cpuPercent, labels)
	}
	const mib = 1 << 20
	memory, err := meter.Int64Histogram(
		MetricDesktopProcessMemory,
		metric.WithUnit("By"),
		metric.WithExplicitBucketBoundaries(
			16*mib,
			32*mib,
			64*mib,
			128*mib,
			256*mib,
			512*mib,
			1024*mib,
			2048*mib,
			4096*mib,
		),
	)
	if err == nil {
		memory.Record(ctx, memoryBytes, labels)
	}
}
