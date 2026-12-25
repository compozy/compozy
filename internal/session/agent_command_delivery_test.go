package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestAgentCommandRejectIfBusy(t *testing.T) {
	t.Parallel()
	manager := &Manager{}
	request := promptRequest{rejectIfBusy: true}

	if _, err := manager.submitBusyPreparedPrompt(
		context.Background(),
		nil,
		request,
		sendPromptPreparation{mode: BusyInputModeSteer},
	); !errors.Is(err, ErrPromptInProgress) {
		t.Fatalf("submitBusyPreparedPrompt() error = %v, want session_busy", err)
	}

	if _, err := manager.submitAdmittedBusyPrompt(
		context.Background(),
		nil,
		request,
		BusyInputModeQueue,
		store.SessionPromptAdmissionRequest{},
	); !errors.Is(err, ErrPromptInProgress) {
		t.Fatalf("submitAdmittedBusyPrompt() error = %v, want session_busy", err)
	}
}

func TestForcedAgentCommandHookRewrite(t *testing.T) {
	t.Parallel()
	manager := &Manager{}

	t.Run("Should deliver an unchanged forced command", func(t *testing.T) {
		t.Parallel()
		request := &promptRequest{
			delivery:        PromptDeliveryAgentCommand,
			authoredMessage: "/compact keep decisions",
		}
		if err := manager.prepareAgentCommandDelivery(
			context.Background(),
			request,
			"/compact keep decisions",
		); err != nil {
			t.Fatalf("prepareAgentCommandDelivery() error = %v", err)
		}
	})

	t.Run("Should refuse a hook rewrite instead of downgrading the command", func(t *testing.T) {
		t.Parallel()
		request := &promptRequest{
			delivery:        PromptDeliveryAgentCommand,
			authoredMessage: "/compact keep decisions",
		}
		err := manager.prepareAgentCommandDelivery(
			context.Background(),
			request,
			"/compact keep decisions and add a summary",
		)
		if !errors.Is(err, ErrCommandRewritten) {
			t.Fatalf("prepareAgentCommandDelivery() error = %v, want command_rewritten", err)
		}
	})

	t.Run("Should name the rewritten token with a single slash", func(t *testing.T) {
		t.Parallel()
		request := &promptRequest{
			delivery:        PromptDeliveryAgentCommand,
			authoredMessage: "/compact keep decisions",
		}
		err := manager.prepareAgentCommandDelivery(
			context.Background(),
			request,
			"/compact changed",
		)
		if !errors.Is(err, ErrCommandRewritten) {
			t.Fatalf("prepareAgentCommandDelivery() error = %v, want command_rewritten", err)
		}
		if !strings.Contains(err.Error(), "/compact") ||
			strings.Contains(err.Error(), "//compact") {
			t.Fatalf("prepareAgentCommandDelivery() error = %v, want a single-slash token", err)
		}
	})

	t.Run("Should refuse a hook rewrite that only changes whitespace", func(t *testing.T) {
		t.Parallel()
		request := &promptRequest{
			delivery:        PromptDeliveryAgentCommand,
			authoredMessage: "/compact keep decisions  ",
		}
		err := manager.prepareAgentCommandDelivery(
			context.Background(),
			request,
			"/compact keep decisions",
		)
		if !errors.Is(err, ErrCommandRewritten) {
			t.Fatalf("prepareAgentCommandDelivery() error = %v, want command_rewritten", err)
		}
	})

	t.Run("Should deliver a forced command whose authored text keeps its trailing spaces", func(t *testing.T) {
		t.Parallel()
		request := &promptRequest{
			delivery:        PromptDeliveryAgentCommand,
			authoredMessage: "/compact keep decisions  ",
		}
		if err := manager.prepareAgentCommandDelivery(
			context.Background(),
			request,
			"/compact keep decisions  ",
		); err != nil {
			t.Fatalf("prepareAgentCommandDelivery() error = %v", err)
		}
	})
}
