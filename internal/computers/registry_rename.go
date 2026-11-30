package computers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
)

// renameCommitTimeout bounds the local write that follows a rename Cloud already accepted.
const renameCommitTimeout = 5 * time.Second

var (
	ErrRenameRejected = &Failure{
		Status:  http.StatusBadRequest,
		Code:    "computer_rename_rejected",
		Message: "Cloud rejected this computer name.",
	}
	ErrRenameNotAllowed = &Failure{
		Status:  http.StatusForbidden,
		Code:    "computer_rename_not_allowed",
		Message: "This account cannot rename that computer.",
	}
	ErrRenameUnavailable = &Failure{
		Status:  http.StatusBadGateway,
		Code:    "computer_rename_unavailable",
		Message: "Cloud could not rename the computer. Try again.",
	}
)

// renameAtCloud renames an added computer on Cloud and returns the Cloud-normalized name.
func (s *registryScope) renameAtCloud(ctx context.Context, id remoteproto.ComputerID, name string) (string, error) {
	s.mu.Lock()
	_, err := s.entry(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	var renamed remoteproto.AccountComputer
	err = s.device(ctx, func(ctx context.Context, credentials cloudclient.Credentials) error {
		var callErr error
		renamed, callErr = s.registry.cloud.RenameComputer(ctx, credentials, id, name)
		return callErr
	})
	if err != nil {
		return "", renameFailure(err)
	}
	if renamed.Name == "" {
		return name, nil
	}
	return renamed.Name, nil
}

func renameFailure(err error) error {
	failure, ok := errors.AsType[*cloudclient.Failure](err)
	if !ok {
		return err
	}
	switch {
	case failure.Status == http.StatusBadRequest:
		return ErrRenameRejected
	case failure.Status == http.StatusNotFound || failure.Code == "computer_not_found":
		return ErrNotFound
	case failure.Status == http.StatusForbidden || failure.Code == "computer_not_owned":
		return ErrRenameNotAllowed
	case failure.Status == http.StatusUnauthorized:
		return err
	default:
		return ErrRenameUnavailable
	}
}
