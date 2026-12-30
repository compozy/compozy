package config

import (
	"errors"
	"fmt"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

func (t AutomationTrigger) validateTarget(path string) (automationpkg.TargetKind, error) {
	targetKind := normalizeConfigAutomationTargetKind(t.TargetKind, t.LoopTarget)
	if err := targetKind.Validate(path + ".target_kind"); err != nil {
		return "", err
	}
	if err := t.validateInstanceScope(targetKind, path); err != nil {
		return "", err
	}
	if targetKind == automationpkg.TargetKindAgent || targetKind == automationpkg.TargetKindAgentInstance {
		return targetKind, t.validateAgentTarget(path)
	}
	return targetKind, t.validateLoopTarget(path)
}

func (t AutomationTrigger) validateLoopTarget(path string) error {
	if t.LoopTarget == nil {
		return errors.New(path + ".loop_target is required when target_kind is \"loop\"")
	}
	if strings.TrimSpace(t.AgentName) != "" {
		return fmt.Errorf("%s.agent must be empty when target_kind is %q", path, automationpkg.TargetKindLoop)
	}
	if strings.TrimSpace(t.Prompt) != "" {
		return fmt.Errorf("%s.prompt must be empty when target_kind is %q", path, automationpkg.TargetKindLoop)
	}
	return validateConfigLoopTarget(t.LoopTarget, path+".loop_target", false)
}
