/** The invented world of the always-on-parity drafts: people, projects, agents and sessions. */
import { agentInstanceFixture } from "@/systems/agent/mocks/instance-fixtures";
import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { AgentInstancePayload } from "@/systems/agent/types";
import type { SessionPayload } from "@/systems/session/types";

import type { DraftAgent, DraftInstance } from "../always-on-agents-shared/fixtures";
import type { RailGroup } from "../always-on-agents-shared/session-frame";

/** Monday, 15:40 in São Paulo. Every clock and date in these drafts agrees with it. */
export const NOW = new Date("2027-01-04T15:40:00-03:00");
export const PROJECT = "storefront";

const minutesAgo = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

function agent(label: string, seed: string, provider = "claude"): DraftAgent {
  return {
    name: seed,
    label,
    description: "",
    kind: "always_on",
    provider,
    model: provider === "codex" ? "gpt-6-astra" : "claude-opus-5-5",
    appearance: { avatar: "generated", seed },
    scopes: [PROJECT],
    active: 1,
  };
}

export const ASSISTANT = agent("Assistant", "assistant");
export const SUPPORT = agent("Support Scribe", "support-scribe");
export const RELEASES = agent("Release Watch", "release-watch", "codex");
export const LEDGER = agent("Ledger Keeper", "ledger-keeper");

export function instanceOf(
  who: DraftAgent,
  state: DraftInstance["state"],
  scope = PROJECT
): DraftInstance {
  return {
    id: `parity-${who.name}-${scope}`,
    agent: who,
    scope,
    state,
    lastCheck: "10m ago",
    nextCheck: "in 20m",
  };
}

/** The Assistant as the API returns it. */
export function assistantInstance(
  overrides: Partial<AgentInstancePayload> = {}
): AgentInstancePayload {
  return agentInstanceFixture({
    id: "ainst-assistant",
    agent_name: "assistant",
    label: "Assistant",
    scope: PROJECT,
    workspace_id: "ws-storefront",
    main_session_id: "sess-main-assistant",
    resolved_appearance: { version: 1, avatar: "generated", seed: "assistant", generation: 1 },
    now: "",
    next_wake_at: new Date(Date.now() + 20 * 60_000).toISOString(),
    last_wake_at: minutesAgo(10),
    daily_budget: { usd: 6 },
    daily_budget_usage: {
      day: "2027-01-04",
      tokens: 412_000,
      known_usd: "2.35",
      has_unpriced_usage: false,
    },
    ...overrides,
  });
}

function session(
  id: string,
  name: string,
  minutes: number,
  overrides: Partial<SessionPayload> & { provider?: string } = {}
): SessionPayload {
  const { provider = "claude", ...rest } = overrides;
  return {
    ...primarySessionFixture,
    id,
    name,
    agent_name: provider,
    runtime: sessionRuntimeWithModel(provider),
    state: "active",
    badge: "idle",
    archived_at: null,
    updated_at: minutesAgo(minutes),
    pull_request: null,
    pull_request_lookup: null,
    ...rest,
  };
}

export const SESSIONS: Record<string, SessionPayload> = {
  copy: session("copy", "Rewrite the checkout copy for the new plans", 2, { badge: "running" }),
  coupon: session("coupon", "Coupon field loses focus after an error", 14, {
    badge: "waiting-for-input",
    provider: "codex",
  }),
  tax: session("tax", "Show the tax line before the payment step", 46),
  address: session("address", "Import the address book from the old store", 180, {
    badge: "done",
    provider: "codex",
  }),
  refunds: session("refunds", "Partial refunds: split one payment into two", 31, {
    badge: "running",
  }),
  ledger: session("ledger", "Compare the December ledger with the bank file", 240),
  guide: session("guide", "First steps guide, second review", 75, { badge: "done" }),
};

/** The sessions list beside the conversation. */
export function railGroups(state: DraftInstance["state"] = "idle"): readonly RailGroup[] {
  return [
    {
      name: PROJECT,
      count: 4,
      instances: [instanceOf(ASSISTANT, state), instanceOf(SUPPORT, "idle")],
      rows: ["copy", "coupon", "tax", "address"],
    },
    {
      name: "billing-api",
      count: 2,
      instances: [instanceOf(LEDGER, "idle", "billing-api")],
      rows: ["refunds", "ledger"],
    },
    { name: "docs-site", count: 1, rows: ["guide"] },
    { name: "mobile-app", count: 6, collapsed: true },
  ];
}
