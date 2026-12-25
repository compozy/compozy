package browser

import (
	"context"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ListWorkspaceDevServers reads the current process snapshot. A listening port
// can serve a binary protocol, so discovery must never connect to it.
func ListWorkspaceDevServers(ctx context.Context, actor Actor, processes ProcessSnapshotter) ([]DevServerInfo, error) {
	if processes == nil || !validActor(actor) || actor.ProfileID == "" || actor.WorkspaceID == "" {
		return nil, denied()
	}
	return listOwnerDevServers(ctx, []Actor{actor}, processes)
}

func listOwnerDevServers(ctx context.Context, owners []Actor, processes ProcessSnapshotter) ([]DevServerInfo, error) {
	if len(owners) == 0 || processes == nil {
		return []DevServerInfo{}, nil
	}
	profile := owners[0].ProfileID
	allowed := make(map[string]string, len(owners))
	for _, owner := range owners {
		allowed[WorkspaceStorageID(profile, owner.WorkspaceID)] = owner.WorkspaceID
	}
	rows, err := processes.DevServers(ctx, profile)
	if err != nil {
		return nil, err
	}
	servers := make([]DevServerInfo, 0, len(rows))
	for _, row := range rows {
		owner, ok := allowed[WorkspaceStorageID(profile, row.WorkspaceID)]
		if !ok {
			continue
		}
		row.WorkspaceID = owner
		u, err := url.Parse(row.URL)
		if err != nil || u.User != nil || (u.Scheme != schemeHTTP && u.Scheme != schemeHTTPS) || row.SessionID == "" {
			continue
		}
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			continue
		}
		host := u.Hostname()
		ip := net.ParseIP(host)
		if ip.IsUnspecified() {
			host = localhostName
		} else if !ip.IsLoopback() && !strings.EqualFold(host, localhostName) {
			continue
		}
		row.URL = u.Scheme + "://" + net.JoinHostPort(host, u.Port())
		if strings.TrimSpace(row.Label) == "" {
			row.Label = u.Host
		}
		servers = append(servers, row)
	}
	return servers, nil
}

func (m *Manager) recentVisits(ctx context.Context, a Actor) (RecentVisits, error) {
	out := RecentVisits{Visits: []RecentVisit{}}
	if err := m.authorizeProfile(ctx, a); err != nil {
		return out, err
	}
	if m.cfg.Runtime.Catalog == nil {
		return out, denied()
	}
	rows, err := m.cfg.Runtime.Catalog.Visits(ctx, a.ProfileID)
	if err != nil {
		return out, err
	}
	seen := make(map[string]bool, len(rows))
	var values RedactedValues
	for _, row := range rows {
		location := journalLocation(row.URL, &values)
		if location == "" || location == blankURL || seen[location] {
			continue
		}
		seen[location] = true
		out.Visits = append(
			out.Visits,
			RecentVisit{
				URL:       location,
				Title:     capChars(values.Scrub(row.Title), 160),
				VisitedAt: time.UnixMilli(row.VisitedAt).UTC(),
			},
		)
	}
	return out, nil
}
