package session

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store"
)

// sessionCatalogDisplayTitle mirrors the visible session identity at the read
// boundary, including the title used when no meaningful name has been persisted.
func sessionCatalogDisplayTitle(info *Info) string {
	name := strings.TrimSpace(info.Name)
	if name != "" && name != info.ID && name != strings.TrimSpace(info.AgentName) {
		return name
	}
	return "New session"
}

// ParseListSearchFields reads the search_fields parameter. It reports whether the search reads the
// visible title and the agent instead of the default fields.
func ParseListSearchFields(value string) (titleAgent bool, err error) {
	switch fields := strings.TrimSpace(value); fields {
	case "":
		return false, nil
	case sessionCatalogSearchTitleAgent:
		return true, nil
	default:
		return false, fmt.Errorf("%w: unsupported search_fields %q", ErrListQueryInvalid, fields)
	}
}

// searchFields gives the search_fields value that the cursor fingerprint has.
func (query *ListQuery) searchFields() string {
	if query.SearchTitleAgent {
		return sessionCatalogSearchTitleAgent
	}
	return ""
}

// listSearch is the parsed form of ListQuery.Search. It does not change after the parse.
type listSearch struct {
	terms []store.SessionCatalogSearchTerm
}

func parseListSearch(search string) *listSearch {
	return &listSearch{terms: store.ParseSessionCatalogSearch(search)}
}

// sessionMatchesSearch gives a live row the same answer as the durable catalog search:
// each term must match in at least one field.
func sessionMatchesSearch(info *Info, query *ListQuery) bool {
	search := query.parsedSearch
	if search == nil {
		search = parseListSearch(query.Search)
	}
	if len(search.terms) == 0 {
		return true
	}
	fields := []string{info.ID, info.Name, info.AgentName, info.Provider}
	if query.SearchTitleAgent {
		fields = []string{sessionCatalogDisplayTitle(info), info.AgentName}
	}
	branches, numbers := sessionLinkedWorkSearchFields(info)
	fields = append(fields, branches...)
	for index, field := range fields {
		fields[index] = searchtext.MatchKey(strings.TrimSpace(field))
	}
	return !slices.ContainsFunc(search.terms, func(term store.SessionCatalogSearchTerm) bool {
		return !containsSubstring(fields, term.Key) &&
			(term.Number == "" || !containsSubstring(numbers, term.Number))
	})
}

func containsSubstring(values []string, part string) bool {
	return slices.ContainsFunc(values, func(value string) bool { return strings.Contains(value, part) })
}

// sessionLinkedWorkSearchFields finds direct work: a branch in the current repository, or a number.
func sessionLinkedWorkSearchFields(info *Info) (branches, numbers []string) {
	for _, item := range info.linkedWork {
		if item.SourceSessionID != "" {
			continue
		}
		if item.Lookup.Cause != "repository_changed" {
			branches = append(branches, item.Branch)
		}
		number := item.PRNumber
		if number == 0 && item.PullRequest != nil {
			number = item.PullRequest.Number
		}
		if number > 0 {
			numbers = append(numbers, strconv.Itoa(number))
		}
	}
	return branches, numbers
}
