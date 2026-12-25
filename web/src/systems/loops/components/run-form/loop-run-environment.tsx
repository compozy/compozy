import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { FolderGit2 } from "@compozy/ui/icons";

import { Field, FieldError, FieldLabel, Input, PillGroup } from "@compozy/ui";

import { WorktreeRefSelect, type WorktreePayload } from "@/systems/workspace";

import {
  environmentSpecForChoice,
  INHERIT_ENVIRONMENT,
  loopEnvironmentItems,
  type LoopEnvironmentChoice,
} from "../../lib/loop-environment-choice";
import { environmentGist } from "../../lib/loop-run-form";
import type { LoopEnvironmentSpec } from "../../types";
import { LoopRailSection } from "../loop-rail-section";

interface LoopRunEnvironmentProps {
  value: LoopEnvironmentSpec | null;
  worktrees: readonly WorktreePayload[];
  gitBacked: boolean;
  disabled?: boolean;
  onChange: (next: LoopEnvironmentSpec | null) => void;
}

/** One explicit environment override for this run; `Inherit` emits no override. */
export function LoopRunEnvironment({
  value,
  worktrees,
  gitBacked,
  disabled = false,
  onChange,
}: LoopRunEnvironmentProps) {
  const locale = useLocale();

  const choice = value?.mode ?? INHERIT_ENVIRONMENT;
  const invalidWorktree = value?.mode === "worktree" && !value.worktree_ref?.trim();
  const items = loopEnvironmentItems(gitBacked, disabled, choice, locale);

  function handleModeChange(next: LoopEnvironmentChoice) {
    onChange(environmentSpecForChoice(next, value));
  }

  return (
    <LoopRailSection
      gist={environmentGist(value, locale)}
      icon={<FolderGit2 aria-hidden="true" className="size-3.5" />}
      title={m.loops_environment({}, { locale })}
    >
      <div className="px-4 py-3" data-mode={choice} data-slot="loop-run-environment">
        <PillGroup
          aria-label={m.loops_run_environment({}, { locale })}
          data-testid="loop-run-environment-mode"
          items={items}
          onChange={handleModeChange}
          size="sm"
          value={choice}
        />
        {value?.mode === "worktree" ? (
          <Field className="mt-3" data-invalid={invalidWorktree ? "" : undefined}>
            <FieldLabel>{m.loops_worktree({}, { locale })}</FieldLabel>
            <WorktreeRefSelect
              ariaLabel={m.loops_run_worktree({}, { locale })}
              disabled={disabled}
              onChange={worktreeRef => onChange({ mode: "worktree", worktree_ref: worktreeRef })}
              testId="loop-run-environment-ref"
              value={value.worktree_ref ?? ""}
              worktrees={worktrees}
            />
            {invalidWorktree ? (
              <FieldError>{m.loops_pick_a_ready_worktree({}, { locale })}</FieldError>
            ) : null}
          </Field>
        ) : null}
        {value?.mode === "directory" ? (
          <Field className="mt-3">
            <FieldLabel htmlFor="loop-run-environment-directory">
              {m.loops_directory({}, { locale })}
            </FieldLabel>
            <Input
              disabled={disabled}
              id="loop-run-environment-directory"
              readOnly
              value={value.directory ?? ""}
            />
          </Field>
        ) : null}
      </div>
    </LoopRailSection>
  );
}
