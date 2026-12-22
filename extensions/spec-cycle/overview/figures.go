package overview

import (
	"fmt"
	"html/template"
	"math"
	"slices"
	"strings"
)

// stripGap is the column gap of a strip in pixels. page.css uses the same value.
const stripGap = 24.0

type stripView struct {
	Items     []stripItemView
	Columns   template.CSS
	Marker    *StripMarker
	Arrow     *arrowView
	MarkerPos int
}

type stripItemView struct {
	StripItem
	Cut bool // The marker follows this item.
}

// arrowView is a bracket above the cards. Box places it, Left tells where the head is.
type arrowView struct {
	Text string
	Box  template.CSS
	Left bool
}

func newStrip(strip *Strip) *stripView {
	n := len(strip.Items)
	if n == 0 {
		return nil
	}
	//nolint:gosec // Built from a number only.
	v := &stripView{Columns: template.CSS(fmt.Sprintf("--n:%d", n))}
	cut := 0
	if strip.Marker != nil && strip.Marker.After >= 1 && strip.Marker.After < n {
		cut = strip.Marker.After
		v.Marker = strip.Marker
		v.MarkerPos = cut
	}
	for i, item := range strip.Items {
		v.Items = append(v.Items, stripItemView{StripItem: item, Cut: i+1 == cut})
	}
	if a := strip.Arrow; a != nil && a.From >= 1 && a.From <= n {
		from, fromPx := stripCenter(a.From, n)
		var to, toPx float64
		switch {
		case a.To >= 1 && a.To <= n && a.To != a.From:
			to, toPx = stripCenter(a.To, n)
		case a.To == 0 && cut > 0:
			to, toPx = stripBoundary(cut, n)
		default:
			return v
		}
		left, leftPx, right, rightPx := from, fromPx, to, toPx
		if to < from {
			left, leftPx, right, rightPx = to, toPx, from, fromPx
		}
		box := fmt.Sprintf("left:calc(%s%% + %spx);width:calc(%s%% + %spx)",
			cssNumber(left), cssNumber(leftPx), cssNumber(right-left), cssNumber(rightPx-leftPx))
		//nolint:gosec // Built from numbers only.
		v.Arrow = &arrowView{Text: a.Text, Box: template.CSS(box), Left: to < from}
	}
	return v
}

// stripCenter returns the center of item i as a percentage of the row plus pixels.
func stripCenter(i, n int) (float64, float64) {
	a := float64(i - 1)
	f := float64(n)
	return 100 * (a/f + 1/(2*f)), stripGap * (a/f - (f-1)/(2*f))
}

// stripBoundary returns the middle of the gap after item i.
func stripBoundary(i, n int) (float64, float64) {
	a := float64(i)
	f := float64(n)
	return 100 * a / f, stripGap * (a/f - 0.5)
}

func cssNumber(v float64) string {
	s := fmt.Sprintf("%.3f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

type limitView struct {
	Limit
	Value    string
	Low      string
	High     string
	Position template.CSS
	Ranged   bool
}

// limits places each value on its range. A range that spans two orders of magnitude or more uses a
// logarithmic scale, so the second result tells the reader about the scale.
func (b *builder) limits(limits []Limit) ([]limitView, bool) {
	views := make([]limitView, 0, len(limits))
	logScale := false
	for _, limit := range limits {
		v := limitView{Limit: limit, Value: firstNonEmpty(limit.ValueLabel, b.measure(limit.Value, limit.Unit))}
		if limit.Min != nil && limit.Max != nil && *limit.Max > *limit.Min {
			low, high, value := *limit.Min, *limit.Max, math.Min(math.Max(limit.Value, *limit.Min), *limit.Max)
			share := (value - low) / (high - low)
			if low > 0 && high/low >= 100 {
				logScale = true
				share = (math.Log(value) - math.Log(low)) / (math.Log(high) - math.Log(low))
			}
			v.Ranged = true
			v.Low = firstNonEmpty(limit.MinLabel, b.measure(low, limit.Unit))
			v.High = firstNonEmpty(limit.MaxLabel, b.measure(high, limit.Unit))
			//nolint:gosec // Built from a number only.
			v.Position = template.CSS("--p:" + cssNumber(share*100) + "%")
		}
		views = append(views, v)
	}
	return views, logScale
}

func (b *builder) measure(value float64, unit string) string {
	if unit == "" {
		return b.lang.number(value)
	}
	return b.lang.number(value) + "\u00a0" + unit
}

// roadView is the delivery plan read from _slices.md.
type roadView struct {
	OK       bool
	Count    int
	Waves    []waveView
	Total    int
	Known    bool // The total is the unique test count of the test document.
	Partial  bool // Some slices have no readable test list and no note.
	Unlinked int
}

type waveView struct {
	Num    int
	Slices []sliceView
}

type sliceView struct {
	Slice
	Total int
	Units []string // One class per test, or nil when the slice has too many tests to draw.
}

// maxSquares is the largest test count that a slice draws as squares.
const maxSquares = 30

func newRoad(facts Facts) *roadView {
	road := &roadView{
		OK:       facts.PlanOK && len(facts.Slices) > 0,
		Count:    len(facts.Slices),
		Known:    facts.TestsKnown,
		Total:    facts.Tests.Unit + facts.Tests.Integration + facts.Tests.EndToEnd,
		Unlinked: facts.Unlinked,
	}
	if !road.OK {
		return road
	}
	// Slices of one wave can run in parallel, so the road groups them by wave. The plan order stays
	// inside each wave.
	ordered := slices.Clone(facts.Slices)
	slices.SortStableFunc(ordered, func(a, b Slice) int { return max(a.Wave, 1) - max(b.Wave, 1) })
	for _, slice := range ordered {
		total := slice.Tests.Unit + slice.Tests.Integration + slice.Tests.EndToEnd
		v := sliceView{Slice: slice, Total: total}
		// A test can belong to more than one slice, so the road total comes from the test document
		// and never from the sum of the slices.
		if !slice.TestsKnown && slice.TestsNote == "" {
			road.Partial = true
		} else if total > 0 && total <= maxSquares {
			v.Units = squares(slice.Tests)
		}
		wave := max(slice.Wave, 1)
		if len(road.Waves) == 0 || road.Waves[len(road.Waves)-1].Num != wave {
			road.Waves = append(road.Waves, waveView{Num: wave})
		}
		last := &road.Waves[len(road.Waves)-1]
		last.Slices = append(last.Slices, v)
	}
	return road
}

func squares(c TestCount) []string {
	units := make([]string, 0, c.Unit+c.Integration+c.EndToEnd)
	for range c.Unit {
		units = append(units, "ut")
	}
	for range c.Integration {
		units = append(units, "it")
	}
	for range c.EndToEnd {
		units = append(units, "e2e")
	}
	return units
}
