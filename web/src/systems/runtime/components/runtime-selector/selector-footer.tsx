import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Brain } from "@compozy/ui/icons";
import { useId, type ReactNode } from "react";

import { type ReasoningEffort, type RuntimeSpeed } from "@/lib/api-contract";
import { Eyebrow } from "@compozy/ui";

import { ReasoningSlider } from "./reasoning-slider";
import { RuntimeSpeedSwitch } from "./speed-switch";
import { type RuntimeReasoningMode, type RuntimeReasoningState } from "./types";

export interface SelectorFooterProps {
  reasoning: RuntimeReasoningState;
  value: ReasoningEffort | "";
  modelName: string;
  onSelect: (effort: ReasoningEffort | "") => void;
  /**
   * Session-level ACP speed request (PR #267). The switch renders only when a
   * surface wires `onSpeedChange` — surfaces whose create contract has no
   * `speed` field never show a control they cannot send.
   */
  speed?: RuntimeSpeed;
  onSpeedChange?: (next: RuntimeSpeed) => void;
  speedDisabled?: boolean;
  providerManaged?: boolean;
  reasoningDisabled?: boolean;
}

function FooterNote({
  mode,
  speedSwitch,
  children,
}: {
  mode: RuntimeReasoningMode;
  speedSwitch: ReactNode;
  children: ReactNode;
}) {
  return (
    <div
      className="flex min-h-10 shrink-0 items-center gap-2.5 border-t border-line-soft bg-popover px-3 py-1.5"
      data-testid="runtime-selector-reasoning"
      data-reasoning-mode={mode}
    >
      <Brain aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
      <span className="min-w-0 flex-1 wrap-anywhere text-small-body text-subtle">{children}</span>
      {speedSwitch}
    </div>
  );
}

/**
 * Single-line popup footer (design ref: runtime-selector-variations.html,
 * variation A): the reasoning control and the ACP speed switch share one row.
 * With selectable levels the row is Eyebrow + compact slider + switch; without
 * them a one-line note keeps the row truthful about what the model supports.
 */
export function SelectorFooter({
  reasoning,
  value,
  modelName,
  onSelect,
  speed,
  onSpeedChange,
  speedDisabled = false,
  providerManaged = false,
  reasoningDisabled = false,
}: SelectorFooterProps) {
  const locale = useLocale();

  // Per-instance id so multiple mounted selectors never collide on one DOM id
  // (the label→slider `aria-labelledby` relationship must stay local).
  const labelId = useId();
  const speedSwitch = onSpeedChange ? (
    <RuntimeSpeedSwitch
      speed={speed ?? "normal"}
      disabled={speedDisabled}
      onSpeedChange={onSpeedChange}
    />
  ) : null;

  if (reasoning.mode === "no-model") {
    return (
      <FooterNote mode="no-model" speedSwitch={speedSwitch}>
        {providerManaged
          ? m.web_core_provider_manages_model_and_reasoning({}, { locale })
          : m.web_core_select_a_model_to_set_reasoning({}, { locale })}
      </FooterNote>
    );
  }

  if (reasoning.mode === "unknown") {
    return (
      <FooterNote mode="unknown" speedSwitch={speedSwitch}>
        {m.web_core_reasoning_options_havent_been_confirmed({}, { locale })}
      </FooterNote>
    );
  }

  if (reasoning.mode === "none") {
    return (
      <FooterNote mode="none" speedSwitch={speedSwitch}>
        {m.web_core_no_reasoning_effort_for_this_model({}, { locale })}
      </FooterNote>
    );
  }

  if (reasoning.mode === "supported-nolevels") {
    return (
      <FooterNote mode="supported-nolevels" speedSwitch={speedSwitch}>
        <b className="font-medium text-muted-foreground">
          {m.web_core_reasoning_is_on({}, { locale })}
        </b>
        {m.web_core_the_provider_decides({}, { locale })}
      </FooterNote>
    );
  }

  return (
    <div
      className="flex h-11 shrink-0 items-center gap-2.5 border-t border-line-soft bg-popover px-3"
      data-testid="runtime-selector-reasoning"
      data-reasoning-mode="levels"
    >
      <Eyebrow id={labelId} className="shrink-0 text-subtle">
        {m.web_core_reasoning({}, { locale })}
      </Eyebrow>
      <ReasoningSlider
        levels={reasoning.levels}
        value={value}
        defaultEffort={reasoning.defaultEffort}
        modelName={modelName}
        labelId={labelId}
        onSelect={onSelect}
        disabled={reasoningDisabled}
      />
      {speedSwitch}
    </div>
  );
}
