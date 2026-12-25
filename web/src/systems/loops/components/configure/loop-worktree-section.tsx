import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Field, FieldLabel, FormSection, Input, PillGroup, Skeleton } from "@compozy/ui";

import { WorktreeRefSelect, type WorktreePayload } from "@/systems/workspace";

import {
  environmentSpecForChoice,
  INHERIT_ENVIRONMENT,
  loopEnvironmentItems,
  type LoopEnvironmentChoice,
} from "../../lib/loop-environment-choice";
import type { LoopEnvironmentSpec } from "../../types";

interface LoopWorktreeSectionProps {
  value: LoopEnvironmentSpec | null;
  worktrees: readonly WorktreePayload[];
  gitBacked: boolean;
  disabled?: boolean;
  onChange: (next: LoopEnvironmentSpec | null) => void;
}

const modeHintsForLocale = (
  locale = getLocale()
): Partial<Record<LoopEnvironmentChoice, string>> => ({
  [INHERIT_ENVIRONMENT]: m.loops_no_loop_default_declared_nodes_choose_their_own({}, { locale }),
});

/**
 * The loop-level environment default.
 *
 * "Inherit" is the rendering of an absent key, so choosing it clears the stored
 * default rather than writing a placeholder mode. A node override always wins
 * over whatever is set here.
 */
export function LoopWorktreeSection({
  value,
  worktrees,
  gitBacked,
  disabled = false,
  onChange,
}: LoopWorktreeSectionProps) {
  const locale = useLocale();

  const mode: LoopEnvironmentChoice = value?.mode ?? INHERIT_ENVIRONMENT;
  const items = loopEnvironmentItems(gitBacked, disabled, mode, locale);
  const hint = modeHintsForLocale(locale)[mode];

  function handleModeChange(next: LoopEnvironmentChoice) {
    onChange(environmentSpecForChoice(next, value));
  }

  return (
    <FormSection title={m.loops_environment_default({}, { locale })}>
      <div data-mode={mode} data-slot="loop-worktree-section">
        <PillGroup
          aria-label={m.loops_loop_environment_default({}, { locale })}
          data-testid="loop-configure-environment-mode"
          items={items}
          onChange={handleModeChange}
          size="sm"
          value={mode}
        />
        {value?.mode === "worktree" ? (
          <div className="mt-2">
            <WorktreeRefSelect
              ariaLabel={m.loops_loop_default_worktree({}, { locale })}
              disabled={disabled}
              onChange={worktreeRef => onChange({ mode: "worktree", worktree_ref: worktreeRef })}
              testId="loop-configure-environment-ref"
              value={value.worktree_ref ?? ""}
              worktrees={worktrees}
            />
          </div>
        ) : null}
        {value?.mode === "directory" ? (
          <Field className="mt-3">
            <FieldLabel htmlFor="loop-configure-environment-directory">
              {m.loops_directory({}, { locale })}
            </FieldLabel>
            <Input
              disabled={disabled}
              id="loop-configure-environment-directory"
              readOnly
              value={value.directory ?? ""}
            />
          </Field>
        ) : null}
        {hint ? <p className="mt-2 text-form-hint leading-relaxed text-subtle">{hint}</p> : null}
      </div>
    </FormSection>
  );
}

/**
 * The environment default's mode picker while it is being read: the real section heading over
 * segment-shaped placeholders. Presentational, so the caller wraps the area in a `SkeletonRegion`.
 */
export function LoopWorktreeSectionSkeleton() {
  const locale = useLocale();

  return (
    <FormSection title={m.loops_environment_default({}, { locale })}>
      <div aria-hidden="true" className="inline-flex items-center gap-1">
        <Skeleton className="h-(--height-pill-group-segment-sm) w-16 rounded-pill" />
        <Skeleton className="h-(--height-pill-group-segment-sm) w-14 rounded-pill" />
        <Skeleton className="h-(--height-pill-group-segment-sm) w-20 rounded-pill" />
      </div>
    </FormSection>
  );
}
