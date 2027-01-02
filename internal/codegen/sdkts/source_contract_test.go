package sdkts

import (
	"reflect"
	"testing"

	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/hooks"
)

func TestHeartbeatSourceContractCompatibility(t *testing.T) {
	t.Parallel()
	gen, err := newGenerator()
	if err != nil {
		t.Fatal(err)
	}
	gen.prepare()
	fields, err := gen.structFields(reflect.TypeFor[source.Request]())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range fields {
		switch field.Name {
		case "kind":
			if field.Optional || field.Type != "string" {
				t.Fatalf("existing extension request kind changed: %+v", field)
			}
		case "params", "state":
			if field.Type != "JSONValue" {
				t.Fatalf("raw source JSON changed shape: %+v", field)
			}
		case "features":
			if !field.Optional || field.Type != "string[]" {
				t.Fatalf("feature negotiation is not optional: %+v", field)
			}
		}
	}
}

func TestSubagentComputerContract(t *testing.T) {
	t.Parallel()
	gen, err := newGenerator()
	if err != nil {
		t.Fatal(err)
	}
	gen.prepare()
	fields, err := gen.structFields(reflect.TypeFor[hooks.SubagentComputerPayload]())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range fields {
		if field.Name == "waiting_for" {
			if field.Optional || field.Type != "string | null" {
				t.Fatalf("remote wait: %+v", field)
			}
			return
		}
	}
	t.Fatal("missing waiting_for")
}
