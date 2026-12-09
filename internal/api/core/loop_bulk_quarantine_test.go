package core_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

type bulkLoopServiceStub struct {
	*stubLoopService
	requeueCalls []contract.LoopBulkNodeReasonRequest
	cancelCalls  []contract.LoopBulkNodeReasonRequest
	amendCalls   []contract.LoopBulkNodeAmendRequest
}

func (s *bulkLoopServiceStub) BulkRequeueLoopNodes(
	_ context.Context,
	_ string,
	_ string,
	req contract.LoopBulkNodeReasonRequest,
	_ actorpkg.Context,
) (contract.LoopBulkNodeResponse, error) {
	s.requeueCalls = append(s.requeueCalls, req)
	return contract.LoopBulkNodeResponse{
		Action:  "requeue",
		Reason:  req.Reason,
		Results: []contract.LoopBulkNodeResultItem{},
	}, nil
}

func (s *bulkLoopServiceStub) BulkCancelLoopNodes(
	_ context.Context,
	_ string,
	_ string,
	req contract.LoopBulkNodeReasonRequest,
	_ actorpkg.Context,
) (contract.LoopBulkNodeResponse, error) {
	s.cancelCalls = append(s.cancelCalls, req)
	return contract.LoopBulkNodeResponse{
		Action:  "cancel",
		Reason:  req.Reason,
		Results: []contract.LoopBulkNodeResultItem{},
	}, nil
}

func (s *bulkLoopServiceStub) BulkAmendLoopNodes(
	_ context.Context,
	_ string,
	_ string,
	req contract.LoopBulkNodeAmendRequest,
	_ actorpkg.Context,
) (contract.LoopBulkNodeResponse, error) {
	s.amendCalls = append(s.amendCalls, req)
	return contract.LoopBulkNodeResponse{
		Action:  "amend",
		Reason:  req.Reason,
		Results: []contract.LoopBulkNodeResultItem{},
	}, nil
}

func newBulkLoopHandlerEngine(t *testing.T, service *bulkLoopServiceStub) http.Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName: "httpapi",
		Loops:         service,
		PollInterval:  time.Millisecond,
	})
	runs := engine.Group("/workspaces/:workspace_id/loop-runs/:run_id/nodes")
	runs.POST("/requeue", handlers.BulkRequeueLoopNodes)
	runs.POST("/cancel", handlers.BulkCancelLoopNodes)
	runs.POST("/amend", handlers.BulkAmendLoopNodes)
	return engine
}

func TestLoopBulkQuarantineHTTPNodeIDsValidation(t *testing.T) {
	t.Parallel()

	type endpointCase struct {
		name         string
		path         string
		omittedBody  string
		nullBody     string
		emptyBody    string
		explicitBody string
		unknownBody  string
		calls        func(*bulkLoopServiceStub) [][]string
	}

	endpoints := []endpointCase{
		{
			name:         "requeue",
			path:         "/workspaces/ws-1/loop-runs/run-1/nodes/requeue",
			omittedBody:  `{"reason":"retired_watch_event"}`,
			nullBody:     `{"reason":"retired_watch_event","node_ids":null}`,
			emptyBody:    `{"reason":"retired_watch_event","node_ids":[]}`,
			explicitBody: `{"reason":"retired_watch_event","node_ids":["build"]}`,
			unknownBody:  `{"reason":"retired_watch_event","unexpected":true}`,
			calls: func(stub *bulkLoopServiceStub) [][]string {
				out := make([][]string, 0, len(stub.requeueCalls))
				for _, call := range stub.requeueCalls {
					out = append(out, call.NodeIDs)
				}
				return out
			},
		},
		{
			name:         "cancel",
			path:         "/workspaces/ws-1/loop-runs/run-1/nodes/cancel",
			omittedBody:  `{"reason":"retired_watch_event"}`,
			nullBody:     `{"reason":"retired_watch_event","node_ids":null}`,
			emptyBody:    `{"reason":"retired_watch_event","node_ids":[]}`,
			explicitBody: `{"reason":"retired_watch_event","node_ids":["build"]}`,
			unknownBody:  `{"reason":"retired_watch_event","unexpected":true}`,
			calls: func(stub *bulkLoopServiceStub) [][]string {
				out := make([][]string, 0, len(stub.cancelCalls))
				for _, call := range stub.cancelCalls {
					out = append(out, call.NodeIDs)
				}
				return out
			},
		},
		{
			name:         "amend",
			path:         "/workspaces/ws-1/loop-runs/run-1/nodes/amend",
			omittedBody:  `{"reason":"retired","events":[{"kind":"loop.execution.completed"}]}`,
			nullBody:     `{"reason":"retired","node_ids":null,"events":[{"kind":"loop.execution.completed"}]}`,
			emptyBody:    `{"reason":"retired","node_ids":[],"events":[{"kind":"loop.execution.completed"}]}`,
			explicitBody: `{"reason":"retired","node_ids":["build"],"events":[{"kind":"loop.execution.completed"}]}`,
			unknownBody:  `{"reason":"retired","unexpected":true,"events":[{"kind":"loop.execution.completed"}]}`,
			calls: func(stub *bulkLoopServiceStub) [][]string {
				out := make([][]string, 0, len(stub.amendCalls))
				for _, call := range stub.amendCalls {
					out = append(out, call.NodeIDs)
				}
				return out
			},
		},
	}

	for _, endpoint := range endpoints {
		t.Run("Should distinguish omitted null and empty node_ids on "+endpoint.name, func(t *testing.T) {
			t.Parallel()
			stub := &bulkLoopServiceStub{stubLoopService: happyLoopService(t)}
			engine := newBulkLoopHandlerEngine(t, stub)

			nullResp := performRequest(t, engine, http.MethodPost, endpoint.path, []byte(endpoint.nullBody))
			assertLoopStatus(t, nullResp.Code, http.StatusBadRequest, nullResp.Body.String())
			if !strings.Contains(nullResp.Body.String(), "node_ids must not be null") {
				t.Fatalf(
					"%s null body = %s, want node_ids null validation error",
					endpoint.name,
					nullResp.Body.String(),
				)
			}

			emptyResp := performRequest(t, engine, http.MethodPost, endpoint.path, []byte(endpoint.emptyBody))
			assertLoopStatus(t, emptyResp.Code, http.StatusBadRequest, emptyResp.Body.String())
			if !strings.Contains(emptyResp.Body.String(), "node_ids must not be empty") {
				t.Fatalf(
					"%s empty body = %s, want node_ids empty validation error",
					endpoint.name,
					emptyResp.Body.String(),
				)
			}

			unknownResp := performRequest(t, engine, http.MethodPost, endpoint.path, []byte(endpoint.unknownBody))
			assertLoopStatus(t, unknownResp.Code, http.StatusBadRequest, unknownResp.Body.String())

			if got := len(endpoint.calls(stub)); got != 0 {
				t.Fatalf("%s rejected requests reached service %d times, want 0", endpoint.name, got)
			}

			omittedResp := performRequest(t, engine, http.MethodPost, endpoint.path, []byte(endpoint.omittedBody))
			assertLoopStatus(t, omittedResp.Code, http.StatusOK, omittedResp.Body.String())

			explicitResp := performRequest(t, engine, http.MethodPost, endpoint.path, []byte(endpoint.explicitBody))
			assertLoopStatus(t, explicitResp.Code, http.StatusOK, explicitResp.Body.String())

			recorded := endpoint.calls(stub)
			if len(recorded) != 2 {
				t.Fatalf("%s service calls = %d, want 2", endpoint.name, len(recorded))
			}
			if recorded[0] != nil {
				t.Fatalf("%s omitted call node_ids = %#v, want nil", endpoint.name, recorded[0])
			}
			if !slices.Equal(recorded[1], []string{"build"}) {
				t.Fatalf("%s explicit call node_ids = %#v, want [build]", endpoint.name, recorded[1])
			}
		})
	}
}
