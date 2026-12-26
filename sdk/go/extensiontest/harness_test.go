package extensiontest_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/extensiontest"
)

func TestPublicProvideConformance(t *testing.T) {
	t.Parallel()

	fixtures := extensiontest.PublicProvideFixtures()
	t.Run("Should expose every public provide fixture", func(t *testing.T) {
		t.Parallel()

		generated := contracts.PublicProvideConformanceFixtures()
		got := normalizeProvideFixtures(fixtures)
		want := normalizeGeneratedProvideFixtures(generated)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("PublicProvideFixtures() = %#v, want %#v", got, want)
		}
	})
	for _, fixture := range fixtures {
		t.Run("Should validate "+fixture.Provide, func(t *testing.T) {
			t.Parallel()

			if err := extensiontest.ValidateProvide(fixture.Provide, fixture.RequiredMethods); err != nil {
				t.Fatalf("ValidateProvide(%q) error = %v", fixture.Provide, err)
			}
			if len(fixture.RequiredMethods) == 0 {
				t.Fatalf("fixture %q has no required methods", fixture.Provide)
			}
			missing := fixture.RequiredMethods[0]
			if err := extensiontest.ValidateProvide(fixture.Provide, fixture.RequiredMethods[1:]); err == nil ||
				!strings.Contains(err.Error(), missing) {
				t.Fatalf("ValidateProvide(%q) error = %v, want missing %q", fixture.Provide, err, missing)
			}
		})
	}

	t.Run("Should reject unsupported provide conformance", func(t *testing.T) {
		t.Parallel()

		if err := extensiontest.ValidateProvide("unknown.provider", []string{
			"unknown/action",
			"unknown/status",
		}); err == nil {
			t.Fatal("ValidateProvide(unknown.provider) error = nil, want unsupported-provide rejection")
		}
	})
}

type provideFixtureIdentity struct {
	Provide         string
	RequiredMethods []string
}

func normalizeProvideFixtures(fixtures []extensiontest.ProvideFixture) []provideFixtureIdentity {
	normalized := make([]provideFixtureIdentity, 0, len(fixtures))
	for _, fixture := range fixtures {
		normalized = append(normalized, provideFixtureIdentity{
			Provide:         fixture.Provide,
			RequiredMethods: slices.Clone(fixture.RequiredMethods),
		})
	}
	slices.SortFunc(normalized, compareProvideFixtureIdentity)
	return normalized
}

func normalizeGeneratedProvideFixtures(
	fixtures []contracts.ProvideConformanceFixture,
) []provideFixtureIdentity {
	normalized := make([]provideFixtureIdentity, 0, len(fixtures))
	for _, fixture := range fixtures {
		normalized = append(normalized, provideFixtureIdentity{
			Provide:         fixture.Provide,
			RequiredMethods: slices.Clone(fixture.RequiredMethods),
		})
	}
	slices.SortFunc(normalized, compareProvideFixtureIdentity)
	return normalized
}

func compareProvideFixtureIdentity(left, right provideFixtureIdentity) int {
	if left.Provide != right.Provide {
		return strings.Compare(left.Provide, right.Provide)
	}
	return slices.Compare(left.RequiredMethods, right.RequiredMethods)
}

func TestHost(t *testing.T) {
	t.Parallel()
	t.Run("Should enforce grants and independent panel limits after initialize", func(t *testing.T) {
		t.Parallel()
		allowed := []sdk.HostAPIMethod{
			sdk.HostAPIMethodSessionsList,
			sdk.HostAPIMethod(contracts.HostAPIMethodViewPatch),
		}
		ready := make(chan *sdk.HostAPI, 1)
		run := func(ctx context.Context, in io.Reader, out, stderr io.Writer) error {
			ext := sdk.NewExtension(sdk.ExtensionDefinition{
				Name: "probe", Version: "1.0.0", Permissions: sdk.PermissionsConfig{Requires: allowed},
			}, sdk.WithStdio(in, out), sdk.WithStderr(stderr))
			ext.OnReady(func(_ context.Context, api *sdk.HostAPI, _ sdk.ExtensionSession) error {
				ready <- api
				return nil
			})
			if err := ext.SessionPanel("news", sdk.PanelHandlers{
				Open:  func(context.Context, sdk.PanelOpenRequest) (sdk.Panel, error) { return sdk.Panel{}, nil },
				Event: func(_ context.Context, event sdk.PanelEvent) error { return event.Updates.Append("feed") },
			}); err != nil {
				return err
			}
			return ext.Run(ctx)
		}
		h := extensiontest.NewHost(t, run, extensiontest.HostOptions{
			Now: func() time.Time { return time.Unix(1, 0) },
			Handlers: map[sdk.HostAPIMethod]sdk.TransportHandler{
				allowed[0]: func(context.Context, json.RawMessage, sdk.JSONRPCRequestEnvelope) (any, error) {
					return []string{}, nil
				},
			},
		})
		offer := extensiontest.Offer("probe", "1.0.0", sdk.InitializeCapabilities{
			Provides: []string{sdk.CapabilityProvideViewProvider}, GrantedPermissions: allowed,
		})
		if _, err := h.Initialize(t.Context(), offer); err != nil {
			t.Fatal(err)
		}
		api := <-ready
		err := api.Request(t.Context(), sdk.HostAPIMethodSessionsEvents, nil, nil)
		if rpc, ok := errors.AsType[*sdk.RPCError](err); !ok || rpc.Code != -32001 {
			t.Fatalf("missing grant = %v", err)
		}
		for range 20 {
			if err := api.Request(t.Context(), allowed[0], nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		if delay, limited := sdk.RetryAfter(
			api.Request(t.Context(), allowed[0], nil, nil),
		); !limited ||
			delay != 100*time.Millisecond {
			t.Fatalf("rate limit = %s, %v", delay, limited)
		}
		frame, err := h.OpenPanel(t.Context(), contracts.ViewOpenRequest{
			ViewSession: "one",
			View:        "ext.probe.news",
			Session:     &contracts.PanelSessionContext{},
			Host:        &contracts.PanelHostCapabilities{},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.SendEvent(
			t.Context(),
			contracts.ViewEvent{ViewSession: "one", Handler: "range", Revision: frame.Revision, Generation: 1, Seq: 1},
		); err != nil {
			t.Fatal(err)
		}
		err = api.Request(
			t.Context(),
			allowed[1],
			contracts.ViewFrame{ViewSession: "one", Revision: "3", Collection: &contracts.ViewCollection{From: "1"}},
			nil,
		)
		if rpc, ok := errors.AsType[*sdk.RPCError](
			err,
		); !ok ||
			!strings.Contains(string(rpc.Data), "view_revision_mismatch") {
			t.Fatalf("stale frame = %v", err)
		}
		if err := h.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if rpc, ok := errors.AsType[*sdk.RPCError](
			api.Request(t.Context(), allowed[0], nil, nil),
		); !ok ||
			rpc.Code != -32004 {
			t.Fatalf("Host API after shutdown = %v", rpc)
		}
	})

	t.Run("Should cancel admitted work without terminating the extension", func(t *testing.T) {
		t.Parallel()
		entered, returned := make(chan struct{}), make(chan struct{})
		run := func(ctx context.Context, in io.Reader, out, stderr io.Writer) error {
			ext := sdk.NewExtension(
				sdk.ExtensionDefinition{Name: "probe", Version: "1.0.0"},
				sdk.WithStdio(in, out),
				sdk.WithStderr(stderr),
			)
			if err := ext.Handle(
				"slow",
				func(ctx context.Context, _ sdk.ExtensionContext, _ json.RawMessage) (any, error) {
					close(entered)
					<-ctx.Done()
					close(returned)
					return nil, ctx.Err()
				},
			); err != nil {
				return err
			}
			return ext.Run(ctx)
		}
		h := extensiontest.NewHost(t, run, extensiontest.HostOptions{})
		if _, err := h.Initialize(
			t.Context(),
			extensiontest.Offer("probe", "1.0.0", sdk.InitializeCapabilities{}),
		); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- h.Call(t.Context(), "slow", struct{}{}, nil) }()
		<-entered
		h.Cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled call = %v", err)
		}
		<-returned
		if err := h.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}
