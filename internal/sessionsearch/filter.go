package sessionsearch

import (
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
)

const (
	// outsideProjects is the project value for work outside a project.
	outsideProjects = "user"
	dateForm        = "2006-01-02"
	daysInWeek      = 7
)

// filterSet has the usable values of all filters. The values of one key are alternatives, and a
// result must satisfy every key. A nil set is no restriction.
type filterSet struct {
	// projects has workspace IDs. The empty ID is work outside a project.
	projects map[string]struct{}
	agents   map[string]struct{}
	shelves  map[string]struct{}
	authors  []searchdb.Author
	period   searchdb.Period
	targets  []targetFilter
}

// resolveFilters gives each filter a status. The names come only from the population of the caller,
// and the dates use the time zone of now.
func resolveFilters(parsed []searchtext.Filter, population *Population, now time.Time) ([]Filter, filterSet) {
	var set filterSet
	filters := make([]Filter, len(parsed))
	for index, filter := range parsed {
		filters[index] = Filter{Filter: filter, Status: set.add(filter, population, now)}
	}
	return filters, set
}

func allApplied(filters []Filter) bool {
	for index := range filters {
		if filters[index].Status != FilterApplied {
			return false
		}
	}
	return true
}

func (f *filterSet) add(filter searchtext.Filter, population *Population, now time.Time) FilterStatus {
	value := searchtext.MatchKey(strings.TrimSpace(filter.Value))
	if value == "" {
		return FilterInvalidValue
	}
	status := FilterApplied
	switch filter.Key {
	case filterFrom:
		return f.addAuthor(value)
	case filterProject:
		f.projects, status = addNames(f.projects, projectsNamed(value, population.Projects))
	case filterAgent:
		f.agents, status = addNames(f.agents, agentsNamed(value, population.Agents))
	case filterIs:
		return f.addShelf(value)
	case filterBefore, filterAfter:
		return f.addDate(filter.Key, value, now)
	case filterFile:
		f.addTarget(searchdb.TargetFile, value)
	case filterCommand:
		f.addTarget(searchdb.TargetCommand, value)
	default:
		return FilterInvalidValue
	}
	return status
}

func (f *filterSet) addAuthor(value string) FilterStatus {
	author, err := ParseAuthor(value)
	if err != nil {
		return FilterInvalidValue
	}
	f.authors = append(f.authors, author)
	return FilterApplied
}

// ParseAuthor reads the name of an author in the query language.
func ParseAuthor(value string) (searchdb.Author, error) {
	switch value {
	case "me":
		return searchdb.AuthorOperator, nil
	case "agent":
		return searchdb.AuthorAgent, nil
	default:
		return "", ErrAuthorInvalid
	}
}

func (f *filterSet) addShelf(value string) FilterStatus {
	switch value {
	case shelfActive, shelfArchived, shelfLater:
		f.shelves, _ = addNames(f.shelves, map[string]struct{}{value: {}})
		return FilterApplied
	default:
		return FilterInvalidValue
	}
}

// addDate keeps the widest limit, because two dates of one key are alternatives.
func (f *filterSet) addDate(key, value string, now time.Time) FilterStatus {
	at, ok := parseDate(value, now)
	switch {
	case !ok:
		return FilterInvalidValue
	case key == filterAfter:
		if f.period.From.IsZero() || at.Before(f.period.From) {
			f.period.From = at
		}
	case f.period.Before.IsZero() || at.After(f.period.Before):
		f.period.Before = at
	}
	return FilterApplied
}

func (f *filterSet) addTarget(kind searchdb.TargetKind, needle string) {
	for index := range f.targets {
		if f.targets[index].kind == kind {
			f.targets[index].needles = append(f.targets[index].needles, needle)
			return
		}
	}
	f.targets = append(f.targets, targetFilter{kind: kind, needles: []string{needle}})
}

// narrow keeps the sessions that the filters select, and never adds one. A title has no author, so
// an author filter leaves only messages.
func (f *filterSet) narrow(refs []SessionRef) []SessionRef {
	kept := make([]SessionRef, 0, len(refs))
	for index := range refs {
		ref := refs[index]
		if !selects(f.projects, ref.WorkspaceID) || !selects(f.agents, ref.AgentName) ||
			!selects(f.shelves, shelfOf(&ref)) {
			continue
		}
		ref.TitleMatch = ref.TitleMatch && len(f.authors) == 0 && f.period.Contains(ref.ActivityAt)
		kept = append(kept, ref)
	}
	return kept
}

func selects(set map[string]struct{}, value string) bool {
	_, ok := set[value]
	return ok || set == nil
}

// The values of the shelf filter.
const (
	shelfActive   = "active"
	shelfArchived = "archived"
	shelfLater    = "later"
)

func shelfOf(ref *SessionRef) string {
	switch {
	case ref.Archived:
		return shelfArchived
	case ref.Later:
		return shelfLater
	default:
		return shelfActive
	}
}

func addNames(set, found map[string]struct{}) (map[string]struct{}, FilterStatus) {
	if len(found) == 0 {
		return set, FilterUnknownValue
	}
	if set == nil {
		return found, FilterApplied
	}
	maps.Copy(set, found)
	return set, FilterApplied
}

func projectsNamed(value string, projects map[string]string) map[string]struct{} {
	if value == outsideProjects {
		return map[string]struct{}{"": {}}
	}
	found := make(map[string]struct{})
	for id, name := range projects {
		if strings.Contains(searchtext.MatchKey(name), value) {
			found[id] = struct{}{}
		}
	}
	return found
}

func agentsNamed(value string, agents []string) map[string]struct{} {
	found := make(map[string]struct{})
	for _, name := range agents {
		if strings.Contains(searchtext.MatchKey(name), value) {
			found[name] = struct{}{}
		}
	}
	return found
}

// parseDate reads the start of a day, or an age in days or weeks. An age keeps the local clock time
// when the offset of the time zone changes.
func parseDate(value string, now time.Time) (time.Time, bool) {
	if day, err := time.ParseInLocation(dateForm, value, now.Location()); err == nil {
		return day, true
	}
	count, unit := value[:len(value)-1], value[len(value)-1:]
	days, err := strconv.ParseInt(count, 10, 16)
	if err != nil || days < 0 {
		return time.Time{}, false
	}
	switch unit {
	case "d":
		return now.AddDate(0, 0, -int(days)), true
	case "w":
		return now.AddDate(0, 0, -daysInWeek*int(days)), true
	default:
		return time.Time{}, false
	}
}
