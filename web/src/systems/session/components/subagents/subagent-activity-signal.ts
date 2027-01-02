import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
import type { StateGlyphState } from "@compozy/ui";

import { subagentCountLabel, subagentsNeedYouLabel } from "./subagent-count-copy";
import type { SubagentCounts } from "./subagent-format";
import { type SubagentDotSignal, subagentDot } from "./subagent-status";

export interface SubagentChipState {
  glyph: StateGlyphState;
  text: string;
  ariaLabel: string;
}

/**
 * Sidebar chip (UT-W17): hidden once everything settled without a failure or
 * pending attention. Glyph by urgency — attention > failed > running, with
 * `delegated` replacing running while the parent has no running turn. Text is
 * `live/total` while anything is live, else the total alone.
 */
export function subagentChipState(
  counts: SubagentCounts,
  parentTurnRunning: boolean,
  locale: Locale = getLocale()
): SubagentChipState | null {
  const { live, total, failed, attention } = counts;
  if (total === 0 || (live === 0 && failed === 0 && attention === 0)) return null;
  const glyph: StateGlyphState =
    attention > 0
      ? "attention"
      : failed > 0
        ? "failed"
        : parentTurnRunning
          ? "running"
          : "delegated";
  if (live > 0) {
    return {
      glyph,
      text: `${live}/${total}`,
      // COPY.md "Subagent Terms" fixes this label; the attention glyph carries "needs you".
      ariaLabel: m.session_subagents_running_of_subagents(
        { live, subagents: subagentCountLabel(total, locale) },
        { locale }
      ),
    };
  }
  return {
    glyph,
    text: String(total),
    ariaLabel: m.session_subagents_subagents_with_failures(
      { subagents: subagentCountLabel(total, locale), failed },
      { locale }
    ),
  };
}

export interface SubagentComposerSignal {
  /** `idle` while nothing runs; `attention` when a live subagent needs you. */
  state: "idle" | "running" | "attention";
  /** The live dot on the subagents icon, as on a subagent's avatar; `null` while nothing runs. */
  dot: SubagentDotSignal | null;
  /** Live subagents beside the icon; `null` while nothing runs. */
  count: number | null;
  ariaLabel: string;
}

/**
 * Composer control: a quiet icon until a subagent runs, then the avatar's live
 * dot (running pulses; one that needs you takes the accent) and the live count.
 * Failures stay in the popover: the control reports activity, not history.
 */
export function subagentComposerSignal(
  counts: SubagentCounts,
  failed = false,
  locale: Locale = getLocale()
): SubagentComposerSignal {
  const { live, total, attention } = counts;
  if (live === 0) {
    // A failed read leaves the roster unknown, not empty.
    const idle =
      total === 0
        ? m.session_subagents_subagents_none_yet({}, { locale })
        : m.session_subagents_subagents_none_running({}, { locale });
    return {
      state: "idle",
      dot: null,
      count: null,
      ariaLabel: failed ? m.session_subagents_subagents_couldnt_load({}, { locale }) : idle,
    };
  }
  const needsYou = attention > 0 ? `, ${subagentsNeedYouLabel(attention, locale)}` : "";
  return {
    state: attention > 0 ? "attention" : "running",
    dot: subagentDot(attention > 0 ? "waiting" : "running"),
    count: live,
    ariaLabel: m.session_subagents_subagents_live_running_needs_you(
      { live, needs_you: needsYou },
      { locale }
    ),
  };
}
