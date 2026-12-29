import type { Locale } from "@compozy/i18n";
import * as tools from "@compozy/i18n/messages/mobile_tools";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import { countText, formatCount, type CountMessages } from "./messages";
import type { ToolCallView } from "./tool-call-model";
import type { SubagentView } from "./transcript-rows";
import { asRecord, textOf } from "./values";

const AGENTS: CountMessages = {
  one: m.mobile_transcript_agents_one,
  other: m.mobile_transcript_agents_other,
};
const AGENTS_RUNNING: CountMessages = {
  one: m.mobile_transcript_agents_running_one,
  other: m.mobile_transcript_agents_running_other,
};

/**
 * How a subagent stands. The call of a provider's own subagent ends with it. A delegated one goes
 * on after its call, and the transcript does not say how it ended.
 */
function stateOf(origin: unknown, call: ToolCallView | null): SubagentView["state"] {
  if (!call || origin === "delegated") return null;
  if (call.state === "running") return "working";
  if (call.state === "failed") return "failed";
  return call.state === "done" ? "done" : "stopped";
}

/** Reads the card of a subagent, with the calls that it made in this transcript. */
export function subagentOf(
  data: unknown,
  call: ToolCallView | null,
  calls: readonly ToolCallView[],
  locale: Locale
): SubagentView {
  const card = asRecord(data);
  const unnamed = m.mobile_transcript_subagent({}, { locale });
  const named = textOf(card.runtime_agent) ?? textOf(card.runtime_provider);
  return {
    id: textOf(card.subagent_id) ?? call?.id ?? named ?? "subagent",
    delegated: card.origin === "delegated",
    title: textOf(card.title) ?? unnamed,
    agentName: named ?? unnamed,
    model: textOf(card.runtime_model),
    state: stateOf(card.origin, call),
    calls,
  };
}

/** "2 agents running", "3 agents · 1 running", "1 agent". */
export function subagentsLabel(agents: readonly SubagentView[], locale: Locale): string {
  const running = agents.filter(agent => agent.state === "working").length;
  const failed = agents.filter(agent => agent.state === "failed").length;
  if (running === agents.length) return countText(AGENTS_RUNNING, running, locale);
  const labels = [countText(AGENTS, agents.length, locale)];
  if (running > 0) {
    labels.push(
      tools.mobile_tools_count_running({ count: formatCount(running, locale) }, { locale })
    );
  }
  if (failed > 0) {
    labels.push(
      tools.mobile_tools_count_failed({ count: formatCount(failed, locale) }, { locale })
    );
  }
  return labels.join(" · ");
}
