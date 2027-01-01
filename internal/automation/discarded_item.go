package automation

import (
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
)

type DiscardedEvent = model.DiscardedEvent

type discardRoute struct {
	ProfileID, WorkspaceID, Kind, FailedRule string
	Scope                                    Scope
	Source                                   ActivationSource
	EndpointSlug, WebhookID                  string
	Timestamp                                time.Time
}

func ruleText(r FilterRule) string {
	return r.Field + " " + r.Op + " " + strings.Join(r.Value, ", ")
}

func discardItem(o PrecheckOwner, id string, item source.Item, index int, now time.Time) (DiscardedEvent, error) {
	raw, err := json.Marshal(item)
	if err != nil {
		return DiscardedEvent{}, err
	}
	route := discardRoute{
		ProfileID:   o.ProfileID,
		WorkspaceID: o.WorkspaceID,
		Kind:        o.Precheck.Kind,
		FailedRule:  ruleText(o.Precheck.Filter[index]),
	}
	e := DiscardedEvent{
		JobID:      o.ID,
		DeliveryID: id + ":" + item.Key,
		Title:      item.Title,
		Summary:    item.Summary,
		RuleIndex:  index,
		At:         now,
	}
	return prepareDiscard(e, route, raw)
}

func prepareDiscard(e DiscardedEvent, route discardRoute, body []byte) (DiscardedEvent, error) {
	id, err := store.NewID("dsc")
	if err != nil {
		return DiscardedEvent{}, err
	}
	e.ID = id
	e.Title = source.SanitizeText(e.Title, 200)
	e.Summary = source.SanitizeText(e.Summary, 1024)
	route.FailedRule = source.SanitizeText(route.FailedRule, 512)
	data, err := json.Marshal(route)
	if err != nil {
		return DiscardedEvent{}, err
	}
	e.Routing = string(data)
	if jsontext.Value(body).IsValid(jsontext.AllowDuplicateNames(true)) {
		e.Payload = redact.ProcessEngine().RedactJSONEverywhere(body)
	} else {
		e.Payload = []byte(redact.String(string(body)))
	}
	e.ContentDigest = fmt.Sprintf("%x", sha256.Sum256(e.Payload))
	return e, nil
}
