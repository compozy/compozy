package providers

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// maxRetryWait is more than one monthly plan period. A later time is a parse error, not a limit.
	maxRetryWait = 32 * 24 * time.Hour
	// retryClockGrace is the period in which a clock time that just passed means "now", because a
	// provider can repeat the old time shortly after the reset.
	retryClockGrace = 15 * time.Minute
	// maxRetryUnixSeconds rejects a number that cannot be Unix seconds, such as milliseconds.
	maxRetryUnixSeconds = 1e11
)

var (
	retryDurationPattern = regexp.MustCompile(
		`(?i)\b(?:retry|resets?|try again) (?:after|in):? ((?:\d+(?:\.\d+)?(?:ms|h|m|s))+)\b`,
	)
	retryUnitPattern = regexp.MustCompile(
		`(?i)\b(?:retry|resets?|try again) (?:after|in):? (\d{1,7})(?: ?(second|minute|hour|day)s?)?(?:[\s).,;"']|$)`,
	)
	retryClockPattern = regexp.MustCompile(
		`(?i)\b(?:resets?|try again)(?: at| on)? ` +
			`(?:(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.? (\d{1,2})(?:st|nd|rd|th)?,?` +
			`(?: (\d{4}),?)?(?: at)? )?` +
			`(\d{1,2})(?::(\d{2}))? ?(am|pm)\b(?: \(([\w+\-/]{1,64})\))?`,
	)
	retrySpaces = strings.NewReplacer("\u00a0", " ", "\u202f", " ")
	retryUnits  = map[string]time.Duration{
		"": time.Second, "second": time.Second, "minute": time.Minute, "hour": time.Hour, "day": 24 * time.Hour,
	}
	retryMonths = map[string]time.Month{
		"jan": time.January, "feb": time.February, "mar": time.March, "apr": time.April,
		"may": time.May, "jun": time.June, "jul": time.July, "aug": time.August,
		"sep": time.September, "oct": time.October, "nov": time.November, "dec": time.December,
	}
)

// RetryAt returns the time at which a provider says that it accepts work again. The structured data
// wins over the text. A clock time without a zone uses the zone of now, because the Codex CLI writes
// the local time of its host. The result is always after now: a time in the past, a time after more
// than one plan period, and a text that no known form matches give false.
func RetryAt(data any, text string, now time.Time) (time.Time, bool) {
	if fields, ok := data.(map[string]any); ok {
		if at, valid := retryInstant(fields["resetsAt"], now); valid {
			return at, true
		}
		if limit, nested := fields["rateLimit"].(map[string]any); nested {
			if at, valid := retryInstant(limit["resetsAt"], now); valid {
				return at, true
			}
		}
	}
	return retryAtFromText(retrySpaces.Replace(text), now)
}

// retryInstant reads the RFC 3339 text of a quota error or the Unix seconds of a rate limit event.
func retryInstant(value any, now time.Time) (time.Time, bool) {
	switch raw := value.(type) {
	case string:
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
		if err != nil {
			return time.Time{}, false
		}
		return usableRetryAt(at, now)
	case float64:
		if raw <= 0 || raw > maxRetryUnixSeconds {
			return time.Time{}, false
		}
		return usableRetryAt(time.Unix(int64(raw), 0), now)
	default:
		return time.Time{}, false
	}
}

func retryAtFromText(text string, now time.Time) (time.Time, bool) {
	if match := retryDurationPattern.FindStringSubmatch(text); match != nil {
		delay, err := time.ParseDuration(strings.ToLower(match[1]))
		if err != nil {
			return time.Time{}, false
		}
		return usableRetryAt(now.Add(delay), now)
	}
	if match := retryUnitPattern.FindStringSubmatch(text); match != nil {
		count, err := strconv.Atoi(match[1])
		if err != nil {
			return time.Time{}, false
		}
		unit := retryUnits[strings.ToLower(match[2])]
		if time.Duration(count) > maxRetryWait/unit {
			return time.Time{}, false
		}
		return usableRetryAt(now.Add(time.Duration(count)*unit), now)
	}
	if match := retryClockPattern.FindStringSubmatch(text); match != nil {
		return retryClockTime(match, now)
	}
	return time.Time{}, false
}

// retryClockTime resolves the groups of retryClockPattern: month, day, year, hour, minute, am or pm,
// and zone. A missing date or year selects the next occurrence.
func retryClockTime(match []string, now time.Time) (time.Time, bool) {
	location := now.Location()
	if zone := match[7]; zone != "" {
		named, err := time.LoadLocation(zone)
		if err != nil {
			return time.Time{}, false
		}
		location = named
	}
	hour, minute := retryNumber(match[4]), retryNumber(match[5])
	if hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}, false
	}
	hour %= 12
	if strings.EqualFold(match[6], "pm") {
		hour += 12
	}
	today := now.In(location)
	if match[1] == "" {
		at := time.Date(today.Year(), today.Month(), today.Day(), hour, minute, 0, 0, location)
		if !at.After(now) {
			if now.Sub(at) <= retryClockGrace {
				return time.Time{}, false
			}
			at = time.Date(today.Year(), today.Month(), today.Day()+1, hour, minute, 0, 0, location)
		}
		return usableRetryAt(at, now)
	}
	month, day, year := retryMonths[strings.ToLower(match[1])], retryNumber(match[2]), retryNumber(match[3])
	if year != 0 {
		return usableRetryAt(time.Date(year, month, day, hour, minute, 0, 0, location), now)
	}
	at := time.Date(today.Year(), month, day, hour, minute, 0, 0, location)
	if !at.After(now) {
		at = time.Date(today.Year()+1, month, day, hour, minute, 0, 0, location)
	}
	return usableRetryAt(at, now)
}

// retryNumber reads a short group of digits. An empty group is zero.
func retryNumber(digits string) int {
	value, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return value
}

// usableRetryAt bounds a reset time and rounds it up to a second, the precision of the public text.
func usableRetryAt(at, now time.Time) (time.Time, bool) {
	at = at.UTC().Add(time.Second - 1).Truncate(time.Second)
	if !at.After(now) || at.After(now.Add(maxRetryWait)) {
		return time.Time{}, false
	}
	return at, true
}
