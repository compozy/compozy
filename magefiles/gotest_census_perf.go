//go:build mage

package main

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
)

const perfCensusSamples = 5

// perfCensusBudget is one performance test, and the limits of the numbers that it attaches.
type perfCensusBudget struct {
	ID         string
	Title      string
	Attachment string
	Limits     []perfCensusLimit
}

type perfCensusLimit struct {
	Label string
	Field string
	MaxMS float64
}

var (
	shellPerfBudget = perfCensusBudget{
		ID:         "E2E-023",
		Title:      "E2E-023: the 11-tab envelope",
		Attachment: "perf-envelope",
		Limits: []perfCensusLimit{
			{Label: "switch", Field: "worstSwitchFrameMs", MaxMS: 50},
			{Label: "peer", Field: "worstPeerConvergenceTaskMs", MaxMS: 50},
		},
	}
	mapPerfBudget = perfCensusBudget{
		ID:         "PT-001",
		Title:      "PT-001: the map opens and pans",
		Attachment: "map-performance",
		Limits: []perfCensusLimit{
			{Label: "open", Field: "openMs", MaxMS: 3000},
			{Label: "pan", Field: "worstPanFrameMs", MaxMS: 50},
		},
	}
)

// TestPerfCensus applies each budget to the median of five independent
// executions. Individual samples stay in the JSON report.
func TestPerfCensus(path string) error {
	report, err := readPlaywrightCensus(path)
	if err != nil {
		return annotatePerfCensus("performance", err)
	}
	var failures []error
	for _, budget := range []perfCensusBudget{shellPerfBudget, mapPerfBudget} {
		if err := report.judgePerf(budget); err != nil {
			failures = append(
				failures,
				annotatePerfCensus(budget.ID, fmt.Errorf("judge %s in %q: %w", budget.ID, path, err)),
			)
		}
	}
	return errors.Join(failures...)
}

func annotatePerfCensus(id string, err error) error {
	fmt.Printf("::error title=%s perf census::%s\n", id, escapeFlakeAnnotation(err.Error()))
	return err
}

func (report playwrightCensus) judgePerf(budget perfCensusBudget) error {
	samples, err := report.perfSamples(budget)
	if err != nil {
		return err
	}
	var exceeded []string
	for _, limit := range budget.Limits {
		values := make([]float64, 0, len(samples))
		for _, sample := range samples {
			values = append(values, sample[limit.Field])
		}
		slices.Sort(values)
		median := values[perfCensusSamples/2]
		fmt.Printf(
			"%s: samples=%d %s=%v median=%gms budget=%gms\n",
			budget.ID, len(samples), limit.Label, values, median, limit.MaxMS,
		)
		if median > limit.MaxMS {
			exceeded = append(exceeded, fmt.Sprintf("median %s=%gms exceeds %gms", limit.Label, median, limit.MaxMS))
		}
	}
	if len(exceeded) > 0 {
		return fmt.Errorf("%s (five samples, no retries)", strings.Join(exceeded, ", "))
	}
	return nil
}

// perfSamples returns the measurements of each execution, by field.
func (report playwrightCensus) perfSamples(budget perfCensusBudget) ([]map[string]float64, error) {
	if len(report.Errors) != 0 {
		return nil, fmt.Errorf("playwright reported %d global errors", len(report.Errors))
	}
	samples := []map[string]float64{}
	for _, spec := range report.specs() {
		if !strings.Contains(spec.Title, budget.Title) {
			continue
		}
		for index, test := range spec.Tests {
			sample, err := test.perfSample(budget)
			if err != nil {
				return nil, fmt.Errorf("performance sample %d in %q (%s): %w", index+1, spec.Title, spec.File, err)
			}
			samples = append(samples, sample)
		}
	}
	if len(samples) != perfCensusSamples {
		return nil, fmt.Errorf("got %d performance samples, require %d", len(samples), perfCensusSamples)
	}
	return samples, nil
}

func (test playwrightCensusTest) perfSample(budget perfCensusBudget) (map[string]float64, error) {
	if test.ExpectedStatus != "passed" || len(test.Results) != 1 || test.Results[0].Status != "passed" ||
		test.Results[0].Retry != 0 {
		return nil, fmt.Errorf("every performance sample must pass its functional assertions without retries")
	}
	var found *playwrightCensusAttachment
	for index, attachment := range test.Results[0].Attachments {
		if attachment.Name != budget.Attachment {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("duplicate performance envelope %q", budget.Attachment)
		}
		found = &test.Results[0].Attachments[index]
	}
	if found == nil {
		return nil, fmt.Errorf("missing performance envelope %q", budget.Attachment)
	}
	return found.perfMeasurements(budget.Limits)
}

func (attachment playwrightCensusAttachment) perfMeasurements(limits []perfCensusLimit) (map[string]float64, error) {
	var data []byte
	var err error
	if attachment.Path != "" {
		data, err = os.ReadFile(attachment.Path)
		if err != nil {
			return nil, fmt.Errorf("read performance attachment %q: %w", attachment.Path, err)
		}
	} else {
		data, err = base64.StdEncoding.DecodeString(attachment.Body)
		if err != nil {
			return nil, fmt.Errorf("decode base64 attachment %q: %w", attachment.Name, err)
		}
	}
	var envelope map[string]any
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf(
			"decode performance attachment %q (%s): %w",
			attachment.Name,
			attachment.Path,
			err,
		)
	}
	measurements := make(map[string]float64, len(limits))
	for _, limit := range limits {
		// A missing measurement is not a measured zero (no long tasks).
		value, ok := envelope[limit.Field].(float64)
		if !ok {
			return nil, fmt.Errorf("missing performance measurements: %s", limit.Field)
		}
		if value < 0 || math.IsInf(value, 0) {
			return nil, fmt.Errorf("invalid performance measurements: %s=%g", limit.Field, value)
		}
		measurements[limit.Field] = value
	}
	return measurements, nil
}
