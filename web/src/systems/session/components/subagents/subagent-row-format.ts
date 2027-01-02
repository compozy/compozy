import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
// Facts a roster row shows beyond its status: who runs it and what it is doing now.

import { subagentErrorText } from "../../lib/subagent-error-text";
import {
  firstLine,
  isSubagentLive,
  subagentDisplay,
  subagentRosterGroups,
  subagentWaitsForQuota,
  type SubagentCounts,
  type SubagentLineTwoTone,
} from "./subagent-format";
import type { SubagentRosterView } from "./subagent-roster";
import type { SubagentView } from "./types";

const CLAUDE_FAMILY =
  /^(?:claude-)?(opus|sonnet|haiku|fable)(?:-(\d+)(?:[-.](\d{1,2}))?)?(?:-\d{8})?(?:\[1m\])?$/i;

/** `claude-sonnet-5-5` and the Agent tool's `sonnet` alias read as names; other ids stay exact. */
export function subagentModelLabel(model: string): string {
  const match = CLAUDE_FAMILY.exec(model.trim());
  if (!match) return model;
  const [, family = "", major, minor] = match;
  const name = `${family[0]?.toUpperCase()}${family.slice(1).toLowerCase()}`;
  return [name, [major, minor].filter(Boolean).join(".")].filter(Boolean).join(" ");
}

/** A provider-native row's `role` is its `subagent_type`; a delegated row names its agent. */
export function subagentNativeKind(subagent: SubagentView): string | null {
  return subagent.origin === "provider_native" ? subagent.role?.trim() || null : null;
}

/** A subagent's recorded runtime as words: the model with its effort, who ran it, and both joined. */
export function subagentRuntimeWords(
  subagent: SubagentView,
  agentLabel: string
): { modelLabel: string; kind: string | null; label: string } {
  const { agent, provider, model, reasoning_effort: effort } = subagent.runtime;
  const kind =
    subagent.origin === "provider_native"
      ? subagentNativeKind(subagent)
      : agent
        ? agentLabel
        : null;
  const modelLabel = model ? [subagentModelLabel(model), effort].filter(Boolean).join(" ") : "";
  return { modelLabel, kind, label: [provider, modelLabel, kind].filter(Boolean).join(" · ") };
}

const TOKEN_FORMAT = {
  en: new Intl.NumberFormat("en", {
    notation: "compact",
    maximumFractionDigits: 1,
  }),
  "pt-BR": new Intl.NumberFormat("pt-BR", {
    notation: "compact",
    maximumFractionDigits: 1,
  }),
};

export function subagentTokenLabel(tokens: number, locale: Locale = getLocale()): string {
  return TOKEN_FORMAT[locale].format(tokens).toLowerCase();
}

export function subagentFinishedLabel(counts: SubagentCounts, locale: Locale): string {
  return m.session_subagents_live_of_total_finished(
    {
      live: counts.total - counts.live,
      total: counts.total,
    },
    { locale }
  );
}

export interface SubagentLiveLine {
  /** The verb that carries color while it is true: `Running`, `Reading`. */
  verb: string;
  text: string;
  tone: SubagentLineTwoTone;
}

/** The row's third line: the failure, or what a live subagent is doing right now. */
export function subagentLiveLine(
  subagent: SubagentView,
  options: { stale?: boolean; now?: number } = {},
  locale: Locale = getLocale()
): SubagentLiveLine | null {
  const display = subagentDisplay(subagent, options, locale);
  if (display.tone === "destructive") {
    const text =
      firstLine(subagentErrorText(subagent, locale)) || firstLine(subagent.result_preview);
    return text ? { verb: "", text, tone: "destructive" } : null;
  }
  if (display.tone === "unconfirmed") return { verb: "", text: display.word, tone: "default" };
  if (display.glyph === "stopped") return { verb: "", text: display.word, tone: "default" };
  if (display.tone !== "live" && display.tone !== "attention") return null;
  if (subagentWaitsForQuota(subagent)) return { verb: "", text: display.word, tone: "default" };
  // A settled child working again stops updating `progress`, so its text would be frozen.
  if (!isSubagentLive(subagent.status)) return { verb: "", text: display.word, tone: "default" };
  const progress = firstLine(subagent.progress);
  // The computer of the child says more than its last progress: it waits, stops or sends its work.
  const settling = subagent.computer && display.clock.kind === "none";
  if (!progress || settling) return { verb: "", text: display.word, tone: "default" };
  const [, verb = "", rest = ""] = /^(\S+ing)(?:\s+(.*))?$/.exec(progress) ?? [];
  return verb
    ? { verb, text: rest, tone: "default" }
    : { verb: "", text: progress, tone: "default" };
}

/** The list's unfolding, widened so the row a reader comes back to is on the page. */
export function subagentRosterViewWith(
  subagents: readonly SubagentView[],
  view: SubagentRosterView,
  id: string | null,
  locale: Locale
): SubagentRosterView {
  const groups = subagentRosterGroups(subagents, locale);
  const pinned = [...groups.failed, ...groups.live];
  const ordered = [...pinned, ...groups.previous];
  const index = ordered.findIndex(subagent => subagent.id === id);
  if (index < 0) return view;
  return {
    limit: Math.max(view.limit, index + 1),
    previousOpen: view.previousOpen || index >= pinned.length,
  };
}
