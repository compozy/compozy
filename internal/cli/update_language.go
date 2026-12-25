package cli

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	compozyupdate "github.com/compozy/compozy/internal/update"
)

const (
	liveUpdateMessage     = "Operation %s has a live executor (pid %d via %s). Not canceled."
	updatedRuntimeMessage = "Updated CompozyOS runtime to %s and restarted the daemon."
	blockedRuntimeMessage = "A runtime update is already in progress (holder pid %d). Retry after it completes."
	updateRestartHint     = " Run `compozy daemon stop && compozy daemon start` to restart the installed runtime."
)

// updateAdviceValue matches the commands and links in the update advice. They stay the same in each language.
var updateAdviceValue = regexp.MustCompile("`[^`]+`|https://\\S+")

func humanUpdateStatus(status compozyupdate.Status) string {
	return humanState("update_status.", string(status))
}

func humanUpdateMethod(method string) string {
	switch compozyupdate.InstallMethod(method) {
	case compozyupdate.InstallMethodDirectBinary,
		compozyupdate.InstallMethodDesktopApp,
		compozyupdate.InstallMethodUnknown:
		return humanLabel(method)
	}
	return method
}

func humanUpdateCancelMessage(record *updateCancelRecord) string {
	if holder := record.Holder; holder != nil &&
		record.Message == fmt.Sprintf(liveUpdateMessage, record.OperationID, holder.PID, holder.Surface) {
		return fmt.Sprintf(humanLabel(liveUpdateMessage), record.OperationID, holder.PID, holder.Surface)
	}
	return humanLabel(record.Message)
}

func humanUpdateMessage(runtime *compozyupdate.RuntimeTrackState, cause error) string {
	message := runtime.Message
	if !usePortuguese() {
		return message
	}
	if runtime.Status == compozyupdate.StatusUpdated &&
		message == fmt.Sprintf(updatedRuntimeMessage, runtime.CurrentVersion) {
		return fmt.Sprintf(humanLabel(updatedRuntimeMessage), runtime.CurrentVersion)
	}
	if blocked, ok := errors.AsType[*compozyupdate.BlockedError](cause); ok && blocked.Operation.Holder != nil {
		pid := blocked.Operation.Holder.PID
		if message == fmt.Sprintf(blockedRuntimeMessage, pid) {
			return fmt.Sprintf(humanLabel(blockedRuntimeMessage), pid)
		}
	}
	if cause != nil && message == strings.TrimSpace(cause.Error()) {
		if text := humanCLIErrorText(cause); text != cause.Error() {
			return strings.TrimSpace(text)
		}
	}
	if original, ok := strings.CutSuffix(message, updateRestartHint); ok {
		return knownUpdateMessage(original) + humanLabel(updateRestartHint)
	}
	return knownUpdateMessage(message)
}

func knownUpdateMessage(message string) string {
	if translated, ok := portugueseOutput()["update_message."+message]; ok {
		return translated
	}
	return message
}

// humanUpdateAdvice returns the manual step for a runtime that this command cannot update.
func humanUpdateAdvice(runtime *compozyupdate.RuntimeTrackState) string {
	if runtime.Status != compozyupdate.StatusUnsupported &&
		(!runtime.Managed || runtime.Status != compozyupdate.StatusAvailable) {
		return ""
	}
	advice := runtime.Recommendation
	if !usePortuguese() {
		return advice
	}
	label, ok := portugueseOutput()["update_advice."+updateAdviceValue.ReplaceAllLiteralString(advice, "%s")]
	if !ok {
		return advice
	}
	var values []any
	for _, value := range updateAdviceValue.FindAllString(advice, -1) {
		values = append(values, value)
	}
	return fmt.Sprintf(label, values...)
}

func renderUpdateExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	if blocked, ok := errors.AsType[*compozyupdate.BlockedError](err); ok && blocked.Error() == err.Error() {
		op := &blocked.Operation
		if op.Holder == nil {
			return humanLabel(
				humanErrorPrefix,
			) + fmt.Sprintf(
				humanLabel("update: operation %s is dormant"),
				op.ID,
			), true
		}
		message := fmt.Sprintf(humanLabel("update: operation %s is held by %s pid %d"),
			op.ID, op.Holder.Surface, op.Holder.PID)
		return humanLabel(humanErrorPrefix) + message, true
	}
	for _, sentinel := range []error{
		compozyupdate.ErrOperationBlocked, compozyupdate.ErrOperationNotFound, compozyupdate.ErrOperationConflict,
		compozyupdate.ErrExecutorFenced, compozyupdate.ErrOperationNotCancelable, compozyupdate.ErrNoCachedRelease,
	} {
		if errors.Is(err, sentinel) && err.Error() == sentinel.Error() {
			return humanLabel(humanErrorPrefix) + humanLabel(sentinel.Error()), true
		}
	}
	return "", false
}
