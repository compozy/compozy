package importer

import (
	"context"
	"crypto/rand"
	"errors"

	"github.com/compozy/compozy/internal/browser"
)

// operation is one import, or one Allow sync. A removal uses it without an ID, only to keep the turn.
type operation struct {
	id        string
	profileID string
	// request identifies the same action, so a second click joins it.
	request string
	result  OperationResult
	failure *LoginImportFailure
}

// begin takes the only turn of the daemon. The same request joins the running operation.
func (s *Service) begin(profileID, request string) (op *operation, started bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if running := s.running; running != nil {
		if running.id != "" && running.profileID == profileID && running.request == request {
			return running, false, nil
		}
		return nil, false, errBusy()
	}
	op = &operation{
		id: "bli_" + rand.Text(), profileID: profileID, request: request, result: OperationRunning,
	}
	s.running, s.operations[op.id] = op, op
	return op, true, nil
}

// hold keeps the turn for a removal, so no import can start between its read and its write.
func (s *Service) hold(profileID string) (release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil {
		return nil, errBusy()
	}
	op := &operation{profileID: profileID}
	s.running = op
	return func() { s.finish(op, nil) }, nil
}

// launch runs the operation for the daemon. The end of the request does not stop it.
func (s *Service) launch(op *operation, run func(context.Context) error) {
	s.mu.Lock()
	closed := s.closed
	if !closed {
		s.workers.Go(func() { s.finish(op, run(s.ctx)) })
	}
	s.mu.Unlock()
	if closed {
		s.finish(op, context.Canceled)
	}
}

func (s *Service) finish(op *operation, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = nil
	op.result = OperationDone
	if err != nil {
		op.result, op.failure = OperationFailed, publicFailure(err)
	}
}

func publicFailure(err error) *LoginImportFailure {
	public, ok := errors.AsType[*browser.Error](err)
	if !ok {
		public, _ = errors.AsType[*browser.Error](sourceFailure(err))
	}
	return &LoginImportFailure{Code: public.Code, Message: public.Message}
}

func (s *Service) importing(profileID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running != nil && s.running.id != "" && s.running.profileID == profileID
}

func (s *Service) busy() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil {
		return errBusy()
	}
	return nil
}

func errBusy() error {
	return failure(browser.ErrorCodeLoginImportBusy, "A different import runs. Wait until it ends.")
}

// started answers the request that started or joined an operation, also if the operation already ended.
func (s *Service) started(ctx context.Context, op *operation) (LoginImportStatus, error) {
	status, err := s.status(ctx, op.profileID)
	if err != nil {
		return LoginImportStatus{}, err
	}
	status.State, status.PausedReason, status.OperationID = StateImporting, "", op.id
	return status, nil
}

// Operation returns the result of one operation. A later operation does not change it.
func (s *Service) Operation(_ context.Context, caller Caller, operationID string) (LoginImportOperation, error) {
	if err := caller.authorize(appWindow); err != nil {
		return LoginImportOperation{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	op := s.operations[operationID]
	if op == nil || op.profileID != caller.ProfileID {
		// An earlier daemon process had it, or it belongs to a different CompozyOS profile.
		return LoginImportOperation{OperationID: operationID, Result: OperationUnknown}, nil
	}
	return LoginImportOperation{OperationID: op.id, Result: op.result, Error: op.failure}, nil
}
