package automation

import (
	"strings"
	"time"

	gocron "github.com/go-co-op/gocron/v2"
)

// cronFires computes the fire times of one cron expression. The library returns both occurrences of
// a wall time that a backward clock change repeats. A fixed hour names one of them, so the second
// one is skipped. An expression with a wildcard hour runs in both.
type cronFires struct {
	cron      gocron.Cron
	location  *time.Location
	fixedHour bool
}

func newCronFires(expression string, location *time.Location, now time.Time) (cronFires, error) {
	cronImpl := gocron.NewDefaultCron(false)
	expr := strings.TrimSpace(expression)
	if err := cronImpl.IsValid(expr, location, now); err != nil {
		return cronFires{}, err
	}
	fields := strings.Fields(expr)
	if name, value, found := strings.Cut(fields[0], "="); found && strings.HasSuffix(name, "TZ") {
		// The library prefers the zone of the expression to the zone of the job.
		if zone, err := time.LoadLocation(value); err == nil {
			location = zone
		}
		fields = fields[1:]
	}
	return cronFires{
		cron:      cronImpl,
		location:  location,
		fixedHour: len(fields) > 1 && !strings.HasPrefix(fields[1], "*") && fields[1] != "?",
	}, nil
}

func (c cronFires) next(after time.Time) time.Time {
	fire := c.cron.Next(after)
	for c.fixedHour && !fire.IsZero() && repeatsWallTime(fire.In(c.location)) {
		fire = c.cron.Next(fire)
	}
	return fire
}

// repeatsWallTime reports whether the local clock showed this time already, before it went back.
func repeatsWallTime(local time.Time) bool {
	start, _ := local.ZoneBounds()
	if start.IsZero() {
		return false
	}
	_, offset := local.Zone()
	_, previous := start.Add(-time.Second).Zone()
	return local.Sub(start) < time.Duration(previous-offset)*time.Second
}
