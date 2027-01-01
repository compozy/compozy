package agentimport

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/redact"
)

type job struct {
	ID      string         `json:"id"`
	Agent   string         `json:"agentId"`
	Name    string         `json:"name"`
	Prompt  string         `json:"prompt"`
	Script  string         `json:"script"`
	Monitor string         `json:"monitor_script"`
	URL     string         `json:"monitor_url"`
	NoAgent bool           `json:"no_agent"`
	Context jsontext.Value `json:"context_from"`
	Repeat  struct {
		Times int `json:"times"`
	} `json:"repeat"`
	Timezone string `json:"timezone"`
	Payload  struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Text    string `json:"text"`
	} `json:"payload"`
	Schedule schedule `json:"schedule"`
}

type schedule struct {
	Kind       string `json:"kind"`
	Expr       string `json:"expr"`
	Expression string `json:"expression"`
	TZ         string `json:"tz"`
	At         string `json:"at"`
	RunAt      string `json:"run_at"`
	Time       string `json:"time"`
	Date       string `json:"date"`
	Minutes    int64  `json:"minutes"`
	EveryMS    int64  `json:"everyMs"`
	AnchorMS   *int64 `json:"anchorMs"`
	AnchorAt   string `json:"anchorAt"`
	Amount     int64  `json:"amount"`
	Unit       string `json:"unit"`
	Weekday    int    `json:"weekday"`
	Day        int    `json:"day"`
	Minute     int    `json:"minute"`
}

func (b *Bundle) readJobs(raw string, seen map[string]bool) {
	if raw == "" {
		return
	}
	var wrap struct {
		Jobs jsontext.Value `json:"jobs"`
	}
	data := jsontext.Value(raw)
	if data.Kind() == '{' {
		if json.Unmarshal(data, &wrap) != nil {
			return
		}
		data = wrap.Jobs
	}
	var list []jsontext.Value
	if data.Kind() == '{' {
		var keyed map[string]jsontext.Value
		if json.Unmarshal(data, &keyed) != nil {
			return
		}
		for _, key := range slices.Sorted(maps.Keys(keyed)) {
			b.decodeJob(keyed[key], key, seen)
		}
	} else if json.Unmarshal(data, &list) == nil {
		for _, v := range list {
			b.decodeJob(v, "", seen)
		}
	}
}

func (b *Bundle) decodeJob(data jsontext.Value, key string, seen map[string]bool) {
	var j job
	if json.Unmarshal(data, &j) != nil {
		return
	}
	j.ID = cmp.Or(j.ID, key)
	if seen != nil && (seen[j.ID] || cmp.Or(j.Agent, mainAgent) != b.Source.key) {
		return
	}
	b.routine(&j, false)
}

func (b *Bundle) routine(j *job, changed bool) {
	e := entry{kind: KindRoutine, key: cmp.Or(j.ID, j.Name, j.Prompt), title: cmp.Or(j.Name, "Routine"), body: j.Prompt}
	switch j.Payload.Kind {
	case "agentTurn":
		e.body = j.Payload.Message
	case "systemEvent":
		e.body = j.Payload.Text
	case "":
	default:
		e.reason = ReasonUnsupported
	}
	switch {
	case j.NoAgent || j.Script != "" || j.Monitor != "" || j.URL != "":
		e.reason = ReasonScript
	case !slices.Contains([]string{"", "null", "[]", `""`}, string(j.Context)):
		e.reason = ReasonChained
	case e.reason != "":
	case strings.TrimSpace(e.body) == "":
		e.reason = ReasonUnsupported
	default:
		e.schedule = j.Schedule.convert(j.Timezone)
		if e.schedule == nil {
			e.reason = ReasonUnsupportedSchedule
		} else if changed || j.Schedule.AnchorMS != nil || j.Schedule.AnchorAt != "" || j.Repeat.Times > 0 {
			e.reason = ReasonScheduleChanged
		} else if strings.Contains(e.body, "[SILENT]") {
			e.reason = ReasonSuspicious
		}
	}
	b.entries = append(b.entries, e)
}

func (s *schedule) convert(zone string) *model.ScheduleSpec {
	spec := &model.ScheduleSpec{Timezone: cmp.Or(s.TZ, zone)}
	switch s.Kind {
	case "cron", "custom":
		spec.Mode = model.ScheduleModeCron
		spec.Expr = cmp.Or(s.Expr, s.Expression)
	case "every", "interval":
		spec.Mode = model.ScheduleModeEvery
		spec.Interval = s.interval()
	case "at", "once":
		spec.Mode = model.ScheduleModeAt
		spec.Time = cmp.Or(s.At, s.RunAt)
		if spec.Time == "" {
			loc, err := time.LoadLocation(cmp.Or(spec.Timezone, "UTC"))
			if err != nil {
				return nil
			}
			at, err := time.ParseInLocation("2006-01-02 15:04", s.Date+" "+s.Time, loc)
			if err != nil {
				return nil
			}
			spec.Time = at.Format(time.RFC3339)
		}
	case "hourly", "daily", "weekdays", "weekly", "monthly":
		spec.Mode = model.ScheduleModeCron
		spec.Expr = s.calendar()
	default:
		return nil
	}
	if redact.String(spec.Timezone) != spec.Timezone || redact.String(spec.Expr) != spec.Expr ||
		spec.Validate("schedule") != nil {
		return nil
	}
	return spec
}

func (s *schedule) calendar() string {
	if s.Kind == "hourly" {
		return fmt.Sprintf("%d * * * *", s.Minute)
	}
	t, err := time.Parse("15:04", s.Time)
	if err != nil {
		return ""
	}
	dom, dow := "*", "*"
	switch s.Kind {
	case "weekdays":
		dow = "1-5"
	case "weekly":
		dow = fmt.Sprint(s.Weekday)
	case "monthly":
		dom = fmt.Sprint(s.Day)
	}
	return fmt.Sprintf("%d %d %s * %s", t.Minute(), t.Hour(), dom, dow)
}

func (s *schedule) interval() string {
	n, unit := s.Minutes, time.Minute
	if s.Kind == "every" {
		n, unit = s.EveryMS, time.Millisecond
	} else if s.Amount != 0 {
		n = s.Amount
		unit = map[string]time.Duration{"minutes": time.Minute, "hours": time.Hour, "days": 24 * time.Hour}[s.Unit]
	}
	if unit == 0 || n <= 0 || n > int64((1<<63-1)/unit) {
		return ""
	}
	return (time.Duration(n) * unit).String()
}
