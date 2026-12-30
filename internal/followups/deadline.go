package followups

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
)

func namedTimezone(zone string) string {
	if zone == "Local" {
		return cmp.Or(config.HostTimezone(), "UTC")
	}
	return zone
}

func (i Item) deadlineReached(now time.Time) bool {
	if i.DueAt.After(now) {
		return false
	}
	if !i.DueDateOnly {
		return true
	}
	loc, err := time.LoadLocation(i.Timezone)
	if err != nil {
		loc = time.UTC
	}
	// Compare calendar days. A local day can have 23 or 25 hours.
	due, current := i.DueAt.In(loc), now.In(loc)
	return due.Year() != current.Year() || due.YearDay() != current.YearDay()
}

var (
	explicitHour = regexp.MustCompile(`(?:(?:at|às|as) \d{1,2}|\d{1,2}h)$`)
	dateTail     = regexp.MustCompile(
		`(?i)^\s*(?:(?:at|às|as)\s+(?:\d{1,2}|noon)|\d{1,2}(?:[:h]\d\d|h|\s*(?:am|pm)))\b`,
	)
	datePattern = regexp.MustCompile(
		`^(?:on |by |until |até |na |no )?(today|tomorrow|hoje|amanhã|amanha|\d{4}-\d{2}-\d{2}|` +
			`(?:(?:this|next|próxima|próximo) )?(?:monday|tuesday|wednesday|thursday|friday|saturday|sunday|` +
			`domingo|segunda|ter[çc]a|quarta|quinta|sexta|s[áa]bado)(?:-feira)?|` +
			`(?:dia )?\d{1,2} de [a-zç]+(?: de \d{4})?|(?:[a-z]+ \d{1,2}|\d{1,2} [a-z]+)(?:,? \d{4})?|` +
			`\d{1,2}/\d{1,2}(?:/\d{4})?)` +
			`(?: (?:morning|afternoon|evening|night|de manhã|à tarde|à noite))?` +
			`(?:[ t]+(?:(?:at|às|as) )?(\d{1,2})(?:[:h](\d\d)?)? *(am|pm)?)?$`,
	)
	relativeDays  = regexp.MustCompile(`^(?:in|em|daqui a) (\d{1,3}) (?:days?|dias?)$`)
	relativeHours = regexp.MustCompile(`^(?:in|em|daqui a) (\d{1,3}|one|two|uma|duas) (?:hours?|horas?)$`)
	portuguese    = regexp.MustCompile(
		`(?i)\b(vou|vamos|envio|mando|prometo|enviarei|farei|aguard(o|ando)|esper(o|ando))\b`,
	)
)

func (i *Item) setDeadline(at time.Time, literal string) error {
	if literal == "" {
		return nil
	}
	_, remaining, found := strings.Cut(i.Quote, literal)
	if !found {
		return ErrQuoteMissing
	}
	loc, err := time.LoadLocation(i.Timezone)
	if err != nil {
		return ErrInvalid
	}
	now := at.In(loc)
	text := strings.ToLower(strings.Join(strings.Fields(literal), " "))
	if match := relativeHours.FindStringSubmatch(text); match != nil {
		hours := map[string]int{"one": 1, "two": 2, "uma": 1, "duas": 2}[match[1]]
		if hours == 0 {
			hours = deadlineNumber(match[1])
		}
		if hours == 0 {
			return ErrInvalid
		}
		i.DueAt = new(now.Add(time.Duration(hours) * time.Hour))
		return nil
	}
	if match := relativeDays.FindStringSubmatch(text); match != nil {
		return i.setClock(now, now.AddDate(0, 0, deadlineNumber(match[1])), "", "", "")
	}
	return i.setCalendarDeadline(now, text, remaining)
}

func (i *Item) setCalendarDeadline(now time.Time, text, remaining string) error {
	if day, found := strings.CutSuffix(text, " at noon"); found {
		text = day + " at 12:00"
	}
	parts := datePattern.FindStringSubmatch(text)
	if parts == nil {
		// Keep the quoted promise without inventing a deadline.
		return nil
	}
	date, err := deadlineDate(now, parts[1], portuguese.MatchString(i.Quote))
	if err != nil || date.IsZero() {
		return err
	}
	if parts[2] == "" && dateTail.MatchString(remaining) {
		return ErrInvalid
	}
	if parts[2] != "" && parts[3] == "" && parts[4] == "" && !explicitHour.MatchString(text) {
		// A count after a date does not specify an hour.
		return i.setClock(now, date, "", "", "")
	}
	return i.setClock(now, date, parts[2], parts[3], parts[4])
}

func deadlineDate(now time.Time, day string, dayFirst bool) (time.Time, error) {
	switch day {
	case "tomorrow", "amanhã", "amanha":
		return now.AddDate(0, 0, 1), nil
	case "today", "hoje":
		return now, nil
	}
	if len(day) == len(time.DateOnly) && day[4] == '-' {
		date, err := time.ParseInLocation(time.DateOnly, day, now.Location())
		if err != nil {
			return time.Time{}, ErrInvalid
		}
		return date, nil
	}
	day, thisWeek := strings.CutPrefix(day, "this ")
	for _, prefix := range []string{"next ", "próxima ", "próximo "} {
		day = strings.TrimPrefix(day, prefix)
	}
	day = strings.TrimSuffix(day, "-feira")
	switch day {
	case "terca":
		day = "terça"
	case "sabado":
		day = "sábado"
	}
	for n, name := range []string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"} {
		if day == name || strings.EqualFold(day, time.Weekday(n).String()) {
			if thisWeek && time.Weekday(n) == now.Weekday() {
				return now, nil
			}
			return now.AddDate(0, 0, 1+(n-int(now.Weekday())+6)%7), nil
		}
	}
	return calendarDate(now, day, dayFirst)
}

// The date pattern limits numeric fields to four digits. An omitted clock field means zero.
func deadlineNumber(value string) int {
	if value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return -1
	}
	return n
}

func monthAndDay(day string, dayFirst bool) (month, number int, year string) {
	parts := strings.Split(day, "/")
	switch {
	case len(parts) >= 2:
		month, number = deadlineNumber(parts[0]), deadlineNumber(parts[1])
		if month > 12 || dayFirst && number <= 12 {
			number, month = month, number
		}
	case strings.Contains(day, " de "):
		parts = strings.Split(strings.TrimPrefix(day, "dia "), " de ")
		number = deadlineNumber(parts[0])
		for n, name := range []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho",
			"julho", "agosto", "setembro", "outubro", "novembro", "dezembro"} {
			if parts[1] == name {
				month = n + 1
				break
			}
		}
	default:
		parts = strings.Fields(strings.ReplaceAll(day, ",", ""))
		if len(parts) < 2 {
			return 0, 0, ""
		}
		if deadlineNumber(parts[0]) > 0 {
			parts[0], parts[1] = parts[1], parts[0]
		}
		number = deadlineNumber(parts[1])
		for m := time.January; m <= time.December; m++ {
			if strings.EqualFold(parts[0], m.String()) || strings.EqualFold(parts[0], m.String()[:3]) {
				month = int(m)
				break
			}
		}
	}
	if len(parts) == 3 {
		year = parts[2]
	}
	return month, number, year
}

func calendarDate(now time.Time, day string, dayFirst bool) (time.Time, error) {
	month, number, explicitYear := monthAndDay(day, dayFirst)
	if month == 0 && !strings.Contains(day, "/") {
		return time.Time{}, nil
	}
	year := now.Year()
	if explicitYear != "" {
		year = deadlineNumber(explicitYear)
	} else if month < int(now.Month()) || month == int(now.Month()) && number < now.Day() {
		year++
	}
	date := time.Date(year, time.Month(month), number, 0, 0, 0, 0, now.Location())
	if int(date.Month()) != month || date.Day() != number {
		return time.Time{}, ErrInvalid
	}
	return date, nil
}

func (i *Item) setClock(now, date time.Time, hourText, minuteText, period string) error {
	hour := deadlineNumber(hourText)
	minute := deadlineNumber(minuteText)
	if period != "" {
		if hour < 1 || hour > 12 {
			return ErrInvalid
		}
		hour %= 12
		if period == "pm" {
			hour += 12
		}
	}
	due := time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, now.Location())
	if due.Hour() != hour || due.Minute() != minute ||
		due.Before(now) && (hourText != "" || date.Year() != now.Year() || date.YearDay() != now.YearDay()) {
		return ErrInvalid
	}
	i.DueAt, i.DueDateOnly = &due, hourText == ""
	return nil
}
