package reviewscore

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/backgroundmodel"
)

type timedRunner struct{ calls int }

func (r *timedRunner) Run(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
	r.calls++
	req.Started(400 * time.Millisecond)
	delay := time.Duration(r.calls) * time.Second / 4
	if r.calls == 30 {
		delay = 10 * time.Second
	}
	<-time.After(delay)
	return backgroundmodel.Response{Choice: backgroundmodel.Choice{Provider: "test", Model: "economy"},
		JSON: json.RawMessage(`{"decision":"allow","risk":"low","reason":"Requested rename"}`)}, nil
}

func TestMeasure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		runner := &timedRunner{}
		report, err := Measure(t.Context(), runner, "test", "instance")
		if err != nil || runner.calls != 30 || len(report.Samples) != 30 || report.P95MS != 7250 ||
			report.Samples[0].StartupMS != 400 ||
			report.Samples[0].Model != "economy" {
			t.Fatalf("measurement = %+v, error = %v", report, err)
		}
	})
}
