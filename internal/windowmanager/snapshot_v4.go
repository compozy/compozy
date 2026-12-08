package windowmanager

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/retired"
)

// Phase 4 flip: set to true when the Tasks/Scheduler Web apps and snapshot_v3/service_contract
// tasks-window assertions are removed.
const retireTaskWindowApps = false

// RetiredTaskApp reports whether app is a retired Task/Scheduler surface mapped to session.
func RetiredTaskApp(app string) (string, bool) {
	return retired.Lookup(retired.App, app)
}

// RetiredApp remains part of the lossless stored-snapshot migration.
func RetiredApp(app string) (string, bool) {
	switch app {
	case "jobs", "triggers":
		return "automations", true
	default:
		if retireTaskWindowApps {
			if replacement, ok := RetiredTaskApp(app); ok {
				return replacement, true
			}
		}
		return app, false
	}
}

func RewriteRetiredAppRoute(app string, route RouteIntent) RouteIntent {
	replacement, isRetired := RetiredApp(app)
	if !isRetired {
		return route
	}
	if replacement == "session" {
		return rewriteRetiredSessionAppRoute(app, route)
	}
	prefix := "/" + app
	if route.Pathname == prefix || route.Pathname == prefix+"/" {
		route.Pathname = "/automations"
		route.Search = maps.Clone(route.Search)
		if route.Search == nil {
			route.Search = RouteSearch{}
		}
		start := `"schedule"`
		if app == "triggers" {
			start = `"event"`
			if event, exists := route.Search["event"]; exists {
				if _, hasQuery := route.Search["q"]; !hasQuery {
					route.Search["q"] = event
				}
				delete(route.Search, "event")
			}
		}
		route.Search["start"] = json.RawMessage(start)
	} else if id, ok := strings.CutPrefix(route.Pathname, prefix+"/"); ok {
		id = strings.TrimSuffix(id, "/")
		if id != "" && !strings.Contains(id, "/") {
			route.Pathname = "/automations" + prefix + "/" + id
		}
	}
	return route
}

func rewriteRetiredSessionAppRoute(app string, route RouteIntent) RouteIntent {
	prefix := "/" + strings.TrimSpace(app)
	if route.Pathname == prefix || strings.HasPrefix(route.Pathname, prefix+"/") {
		route.Pathname = "/sessions"
		route.Search = RouteSearch{}
	}
	return route
}

func MigrateSnapshotV4(encoded []byte) (SnapshotV5, error) {
	var snapshot SnapshotV5
	if err := decodeSnapshotJSON(encoded, &snapshot); err != nil {
		return SnapshotV5{}, fmt.Errorf("decode v4 snapshot: %w", err)
	}
	if snapshot.Version != 4 {
		return SnapshotV5{}, fmt.Errorf("snapshot version %d is not 4", snapshot.Version)
	}
	snapshot.Version = 5
	return snapshot, nil
}

func rewriteRetiredWindow(window Window) Window {
	if replacement, retired := RetiredApp(window.App); retired {
		window.Route = RewriteRetiredAppRoute(window.App, window.Route)
		for i, route := range window.NavStack {
			window.NavStack[i] = RewriteRetiredAppRoute(window.App, route)
		}
		window.App = replacement
	}
	return window
}
