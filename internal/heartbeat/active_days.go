package heartbeat

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Weekday string

var weekdays = [...]Weekday{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func parseWeekdays(value any, field string) ([]Weekday, error) {
	raw, ok := value.([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("invalid_active_days: %s requires at least one weekday", field)
	}
	var selected [7]bool
	for _, item := range raw {
		token, ok := item.(string)
		index := slices.Index(weekdays[:], Weekday(strings.ToLower(strings.TrimSpace(token))))
		if !ok || index < 0 {
			return nil, fmt.Errorf("invalid_active_days: %s accepts mon through sun", field)
		}
		selected[index] = true
	}
	var days []Weekday
	for i, day := range weekdays {
		if selected[i] {
			days = append(days, day)
		}
	}
	return days, nil
}

func matchesWeekday(days []Weekday, local time.Time) bool {
	return days == nil || slices.Contains(days, weekdays[(int(local.Weekday())+6)%7])
}

func (p Preferences) dayLocation() (*time.Location, error) {
	zone := p.Timezone
	if zone == "" && len(p.ActiveHours) > 0 {
		zone = p.ActiveHours[0].Timezone
	}
	if zone == "" && len(p.QuietWindows) > 0 {
		zone = p.QuietWindows[0].Timezone
	}
	if zone == "" {
		return time.Local, nil
	}
	return time.LoadLocation(zone)
}

const preferenceTimezone = "timezone"

func (p Preferences) AllowsAtDetailed(now time.Time) (bool, string, error) {
	loc, err := p.dayLocation()
	if err != nil {
		return false, "", err
	}
	local := now.In(loc)
	dayAllowed := matchesWeekday(p.ActiveDays, local)
	active := len(p.ActiveHours) == 0 && dayAllowed
	for _, window := range p.ActiveHours {
		inside, err := window.contains(now, p.ActiveDays, local)
		if err != nil {
			return false, "", err
		}
		if inside {
			active = true
			break
		}
	}
	if !active {
		if !dayAllowed {
			return false, string(WakeReasonOutsideActiveDays), nil
		}
		return false, string(WakeReasonQuietWindow), nil
	}
	for _, window := range p.QuietWindows {
		quiet, err := window.Contains(now)
		if err != nil {
			return false, "", err
		}
		if quiet {
			return false, string(WakeReasonQuietWindow), nil
		}
	}
	return true, "", nil
}

// NextAllowedCheckTime considers wall-clock boundaries, including the next zone transition.
// It never advances a local day by a fixed 24 hours.
func NextAllowedCheckTime(now time.Time, cadence time.Duration, id string, prefs Preferences) time.Time {
	due := NextCheckTime(now, cadence, id)
	if allowed, err := prefs.AllowsAt(due); allowed || err != nil {
		return due
	}
	loc, err := prefs.dayLocation()
	if err != nil {
		return due
	}
	jitter := due.Sub(now) - cadence
	var next time.Time
	consider := func(at time.Time) {
		if at.Before(due) || (!next.IsZero() && !at.Before(next)) {
			return
		}
		if ok, err := prefs.AllowsAt(at); err == nil && ok {
			next = at
		}
	}
	boundary := func(loc *time.Location, hour, minute int) {
		base := due.In(loc)
		for offset := 0; offset <= 8; offset++ {
			day := base.AddDate(0, 0, offset)
			at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
			consider(at)
			_, transition := day.ZoneBounds()
			if !transition.IsZero() && transition.Before(due.AddDate(0, 0, 9)) {
				consider(transition)
			}
		}
	}
	boundary(loc, 0, 0)
	for _, windows := range [][]TimeWindow{prefs.ActiveHours, prefs.QuietWindows} {
		for _, window := range windows {
			zone, err := time.LoadLocation(window.Timezone)
			if err != nil {
				return due
			}
			for _, wall := range []string{window.Start, window.End} {
				clock, err := parseClock(wall)
				if err != nil {
					return due
				}
				boundary(zone, clock.Hour(), clock.Minute())
			}
		}
	}
	if next.IsZero() {
		return due.AddDate(0, 0, 7)
	}
	if allowed, err := prefs.AllowsAt(next.Add(jitter)); err == nil && allowed {
		return next.Add(jitter)
	}
	return next
}

func NextCheckTime(now time.Time, cadence time.Duration, id string) time.Time {
	hash := sha256.Sum256([]byte(id))
	return now.Add(cadence + time.Duration(binary.LittleEndian.Uint64(hash[:8])%1000)*(cadence/10000))
}
