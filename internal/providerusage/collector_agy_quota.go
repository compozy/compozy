package providerusage

import (
	"cmp"
	"strings"
)

type agyQuotaBucket struct {
	ID        string   `json:"bucketId"`
	Name      string   `json:"displayName"`
	Window    string   `json:"window"`
	Remaining *float64 `json:"remainingFraction"`
	Disabled  bool     `json:"disabled"`
	Reset     string   `json:"resetTime"`
}

type agyQuotaSummary struct {
	Buckets []agyQuotaBucket `json:"buckets"`
	Groups  []struct {
		Name    string           `json:"displayName"`
		Buckets []agyQuotaBucket `json:"buckets"`
	} `json:"groups"`
}

// windows maps each enabled bucket to one window; grouped buckets carry their group's name.
func (summary agyQuotaSummary) windows() ([]Window, error) {
	var result []Window
	seen := map[string]struct{}{}
	add := func(group string, bucket agyQuotaBucket) error {
		if bucket.Disabled {
			return nil
		}
		window, err := agyWindow(group, bucket)
		if err != nil {
			return err
		}
		if _, duplicate := seen[window.ID]; duplicate {
			return NewUsageError(ErrorCodeParseError, agyLabel)
		}
		seen[window.ID] = struct{}{}
		result = append(result, window)
		return nil
	}
	for _, bucket := range summary.Buckets {
		if err := add("", bucket); err != nil {
			return nil, err
		}
	}
	for _, group := range summary.Groups {
		for _, bucket := range group.Buckets {
			if err := add(group.Name, bucket); err != nil {
				return nil, err
			}
		}
	}
	if len(result) == 0 {
		return nil, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	sortAgyWindows(result)
	return result, nil
}

func agyWindow(group string, bucket agyQuotaBucket) (Window, error) {
	slug := strings.Trim(collectorModelSlug.ReplaceAllString(strings.ToLower(bucket.ID), "-"), "-")
	if slug == "" {
		return Window{}, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	// Known durations use the shared Session/Daily/Weekly labels; others keep the provider's name.
	window := Window{Kind: WindowKindOther, Label: cmp.Or(bucket.Name, bucket.ID)}
	if seconds, ok := agyWindowSeconds[strings.ToLower(bucket.Window)]; ok {
		window = collectorWindow(seconds)
	}
	window.ID = "bucket:" + slug
	window.ResetsAt = collectorReset(bucket.Reset)
	if group != "" {
		window.Label = group + " · " + window.Label
	}
	remaining, ok := agyRemainingFraction(bucket.Remaining, bucket.Reset)
	if !ok || !validCollectorPercent(*remaining) || *remaining > 1 {
		return Window{}, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	window.UsedPercent = new((1 - *remaining) * 100)
	return window, nil
}

// agyRemainingFraction reads a quota fraction from proto3 JSON, which omits a zero
// remainingFraction: an exhausted quota arrives with only its resetTime. A quota with
// neither field carries no measurement.
func agyRemainingFraction(remaining *float64, reset string) (*float64, bool) {
	if remaining != nil {
		return remaining, true
	}
	if strings.TrimSpace(reset) == "" {
		return nil, false
	}
	return new(0.0), true
}

var agyWindowSeconds = map[string]int64{
	"5h":                     18000,
	string(WindowKindDaily):  86400,
	"1d":                     86400,
	string(WindowKindWeekly): 604800,
	"7d":                     604800,
}
