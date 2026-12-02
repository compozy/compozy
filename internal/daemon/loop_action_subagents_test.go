package daemon

import (
	"context"
	"testing"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestLoopActionSubagentAwaiterExcludesProviderNativeSubagents(t *testing.T) {
	t.Parallel()

	native := store.SessionSubagent{
		ID: "native-child", Origin: store.SubagentOriginProviderNative, Status: store.SubagentStatusRunning,
	}
	updates := make(chan session.SubagentUpdate, 1)
	updates <- session.SubagentUpdate{Subagent: session.Subagent{SessionSubagent: native}}
	close(updates)
	service := &loopActionSubagentServiceStub{
		page:    store.SubagentPage{Items: []store.SessionSubagent{native}},
		updates: updates,
	}
	awaiter := newLoopActionSubagentAwaiter(service, nil, nil)

	subagents, err := awaiter.ListHostSubagents(t.Context(), looppkg.WorkspaceID("ws-1"), "parent")
	if err != nil {
		t.Fatalf("ListHostSubagents() error = %v", err)
	}
	if len(subagents) != 0 {
		t.Fatalf("ListHostSubagents() = %#v, want no host-mediated subagents", subagents)
	}

	observed, cancel, err := awaiter.SubscribeHostSubagents(t.Context(), "parent")
	if err != nil {
		t.Fatalf("SubscribeHostSubagents() error = %v", err)
	}
	defer cancel()
	if _, ok := <-observed; ok {
		t.Fatal("SubscribeHostSubagents() emitted a provider-native subagent")
	}
}

type loopActionSubagentServiceStub struct {
	session.SubagentService
	page    store.SubagentPage
	updates <-chan session.SubagentUpdate
}

var _ session.SubagentService = (*loopActionSubagentServiceStub)(nil)
var _ session.SubagentUpdateSubscriber = (*loopActionSubagentServiceStub)(nil)

func (s *loopActionSubagentServiceStub) List(context.Context, store.SubagentListQuery) (store.SubagentPage, error) {
	return s.page, nil
}

func (s *loopActionSubagentServiceStub) SubscribeSubagentUpdates(
	context.Context,
	string,
) (<-chan session.SubagentUpdate, func(), error) {
	return s.updates, func() {}, nil
}
