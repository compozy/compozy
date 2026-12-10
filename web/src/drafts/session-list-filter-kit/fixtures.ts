/**
 * One operator on this computer: three projects, five providers, eleven models and nine agents.
 * The active list mixes roots, child sessions, subagents and always-on mains; the archive holds
 * finished threads, archived children whose parent still runs, and one whose parent was deleted.
 */
import type {
  RuntimeModelOption,
  RuntimeProviderOption,
} from "@/systems/runtime/components/runtime-selector/types";
import type { SessionRuntimeLabel } from "@/systems/session/hooks/use-session-runtime-label";
import { primarySessionFixture, sessionFixtures } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

export const PROJECTS: Readonly<Record<string, string>> = {
  ws_compozy: "compozy",
  ws_worqio: "worqio-platform",
  ws_proto: "proto",
};

export function projectName(workspaceId: string | null | undefined): string {
  return (workspaceId && PROJECTS[workspaceId]) || "Unknown project";
}

export interface ProviderFixture {
  id: string;
  label: string;
}

export const PROVIDERS: readonly ProviderFixture[] = [
  { id: "claude", label: "Claude Code" },
  { id: "codex", label: "Codex" },
  { id: "agy", label: "Google Antigravity" },
  { id: "opencode", label: "OpenCode" },
  { id: "pi", label: "Pi" },
];

export interface ModelFixture {
  id: string;
  label: string;
  provider: string;
}

export const MODELS: readonly ModelFixture[] = [
  { id: "claude-opus-5-5", label: "Opus 5.5", provider: "claude" },
  { id: "claude-sonnet-5-5", label: "Sonnet 5.5", provider: "claude" },
  { id: "claude-fable-5-2", label: "Fable 5.2", provider: "claude" },
  { id: "claude-haiku-5-5", label: "Haiku 5.5", provider: "claude" },
  { id: "gpt-6.2-sol", label: "GPT-6.2 Sol", provider: "codex" },
  { id: "gpt-6.1-terra", label: "GPT-6.1 Terra", provider: "codex" },
  { id: "gpt-6.1-astra", label: "GPT-6.1 Astra", provider: "codex" },
  { id: "gemini-3.5-pro", label: "Gemini 3.5 Pro", provider: "agy" },
  { id: "gemini-3.5-flash", label: "Gemini 3.5 Flash", provider: "agy" },
  { id: "kimi-k3", label: "Kimi K3", provider: "opencode" },
  { id: "pi-agent-1", label: "Pi Agent 1", provider: "pi" },
];

/** The same providers and models, in the shapes the model picker reads from the catalogs. */
export const RUNTIME_PROVIDERS: readonly RuntimeProviderOption[] = PROVIDERS.map(provider => ({
  id: provider.id,
  name: provider.label,
}));

export const RUNTIME_MODELS: readonly RuntimeModelOption[] = MODELS.map(model => ({
  id: model.id,
  provider: model.provider,
  name: model.label,
  efforts: model.provider === "pi" ? [] : ["low", "medium", "high"],
  availability: "live",
  curated: true,
}));

/** The operator's starred models in the picker. */
export const FAVORITE_MODELS: readonly string[] = ["claude/claude-opus-5-5", "codex/gpt-6.2-sol"];

const MODEL_BY_ID = new Map(MODELS.map(model => [model.id, model]));
const PROVIDER_BY_ID = new Map(PROVIDERS.map(provider => [provider.id, provider]));

export function modelOf(session: SessionPayload): ModelFixture | undefined {
  const id = session.runtime.effective?.model ?? "";
  return MODEL_BY_ID.get(id);
}

export function providerOf(session: SessionPayload): string {
  return session.runtime.effective?.provider ?? "claude";
}

/** The row's runtime words, as `useSessionRowRuntimeLabel` builds them from the catalogs. */
export function runtimeLabel(session: SessionPayload): SessionRuntimeLabel {
  const provider = providerOf(session);
  const providerLabel = PROVIDER_BY_ID.get(provider)?.label ?? provider;
  const model = modelOf(session);
  const effort = session.runtime.effective?.reasoning_effort ?? "";
  const words = model ? [model.label, effort].filter(Boolean).join(" ") : "";
  return { provider, label: words ? `${providerLabel} · ${words}` : providerLabel, model: words };
}

/** Agents in the catalog of `session-list-declutter-fixtures`, so faces and icons resolve. */
export const AGENTS: readonly { name: string; label: string }[] = [
  { name: "general", label: "General" },
  { name: "code_implementer", label: "Code implementer" },
  { name: "orchestrator", label: "Orchestrator" },
  { name: "reviewer", label: "Reviewer" },
  { name: "spec_conductor", label: "Spec conductor" },
  { name: "open-design-designer", label: "Open Design designer" },
  { name: "release-captain", label: "Release captain" },
  { name: "docs-writer", label: "Docs writer" },
];

const NOW = Date.now();
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString();

const LINEAGE_BASE = sessionFixtures.find(session => session.lineage)?.lineage;
if (!LINEAGE_BASE) throw new Error("Missing a session fixture with lineage");

type Kind = "root" | "child" | "subagent" | "always-on" | "automation";

interface Spec {
  id: string;
  name: string;
  ws?: string;
  agent?: string;
  model?: string;
  effort?: string;
  kind?: Kind;
  parent?: string;
  /** The parent's title as the catalog sends it; empty when the parent was deleted. */
  parentTitle?: string;
  badge?: SessionPayload["badge"];
  minutes?: number;
  archived?: boolean;
  children?: number;
  subagents?: number;
}

function session(spec: Spec): SessionPayload {
  const {
    kind = "root",
    model = "claude-opus-5-5",
    effort = "high",
    minutes = 30,
    badge = "done",
  } = spec;
  const provider = MODEL_BY_ID.get(model)?.provider ?? "claude";
  const lineage =
    kind === "child" || kind === "subagent"
      ? {
          ...LINEAGE_BASE!,
          kind: "spawn" as const,
          parent_session_id: spec.parent ?? "",
          root_session_id: spec.parent ?? "",
          spawn_role: kind === "subagent" ? "subagent" : "worker",
        }
      : null;
  return {
    ...primarySessionFixture,
    id: spec.id,
    name: spec.name,
    workspace_id: spec.ws ?? "ws_compozy",
    agent_name: spec.agent ?? "general",
    type: kind === "child" || kind === "subagent" ? "spawned" : "user",
    instance_id: kind === "always-on" ? `inst_${spec.id}` : undefined,
    runtime: {
      ...primarySessionFixture.runtime,
      effective: { provider, model, reasoning_effort: effort },
    },
    state: spec.archived || badge === "done" ? "stopped" : "active",
    badge,
    board_column: badge === "running" ? "working" : "done",
    archived_at: spec.archived ? ago(minutes - 5) : null,
    updated_at: ago(minutes),
    created_at: ago(minutes + 40),
    lineage,
    parent_title: spec.parentTitle,
    children: spec.children
      ? {
          total: spec.children,
          done: spec.children,
          in_review: 0,
          needs_you: 0,
          waiting: 0,
          working: 0,
        }
      : null,
    subagent_summary: spec.subagents
      ? { total: spec.subagents, live: 0, failed: 0, attention: 0, most_urgent: "" }
      : null,
    pull_request: null,
    pull_request_lookup: null,
  };
}

export interface SessionKind {
  kind: Kind;
}

/** What the Type filter reads: lineage, spawn role and the always-on instance. */
export function kindOf(item: SessionPayload): Kind {
  if (item.instance_id) return "always-on";
  if (item.lineage?.spawn_role === "subagent") return "subagent";
  if (item.lineage?.kind === "spawn") return "child";
  if (item.id.startsWith("auto")) return "automation";
  return "root";
}

const ACTIVE_SPECS: Spec[] = [
  {
    id: "maestro",
    name: "Maestro",
    agent: "orchestrator",
    kind: "always-on",
    badge: "running",
    minutes: 1,
  },
  {
    id: "a1",
    name: "Merge train and release: squash the pending PRs",
    agent: "orchestrator",
    badge: "running",
    minutes: 2,
    children: 3,
    subagents: 2,
  },
  {
    id: "a1c1",
    name: "main reds E2: session move Go integration",
    kind: "child",
    parent: "a1",
    agent: "code_implementer",
    model: "claude-opus-5-5",
    minutes: 3,
    badge: "running",
  },
  {
    id: "a1c2",
    name: "Rebase #2180 on main and rerun CI",
    kind: "child",
    parent: "a1",
    agent: "code_implementer",
    model: "gpt-6.2-sol",
    effort: "xhigh",
    minutes: 6,
  },
  {
    id: "a1c3",
    name: "Release notes for v0.8.5",
    kind: "child",
    parent: "a1",
    agent: "docs-writer",
    model: "claude-sonnet-5-5",
    minutes: 9,
  },
  {
    id: "a1s1",
    name: "Check which PRs touch the session catalog",
    kind: "subagent",
    parent: "a1",
    agent: "general",
    model: "claude-sonnet-5-5",
    minutes: 4,
  },
  {
    id: "a1s2",
    name: "Read the failing E2E logs",
    kind: "subagent",
    parent: "a1",
    agent: "general",
    model: "claude-haiku-5-5",
    effort: "",
    minutes: 5,
  },
  {
    id: "a2",
    name: "Archived list shows children flat instead of nested",
    badge: "waiting-for-input",
    minutes: 4,
  },
  {
    id: "a3",
    name: "Fix migration 0385 FORCE RLS zero-row update",
    ws: "ws_worqio",
    agent: "code_implementer",
    model: "gpt-6.2-sol",
    effort: "xhigh",
    minutes: 12,
  },
  {
    id: "a4",
    name: "Fix useHotkeys circular init crash and staging UI polish",
    ws: "ws_worqio",
    agent: "code_implementer",
    model: "claude-opus-5-5",
    minutes: 18,
  },
  {
    id: "a5",
    name: "Review PR #2167: accumulating load more",
    agent: "reviewer",
    model: "gpt-6.1-terra",
    minutes: 26,
  },
  {
    id: "a6",
    name: "Spec: session filters by model, type and agent",
    agent: "spec_conductor",
    model: "claude-fable-5-2",
    minutes: 33,
    children: 2,
  },
  {
    id: "a6c1",
    name: "Research: archived hierarchy and toolbar",
    kind: "child",
    parent: "a6",
    agent: "general",
    model: "claude-sonnet-5-5",
    minutes: 34,
  },
  {
    id: "a6c2",
    name: "Research: filter references and components",
    kind: "child",
    parent: "a6",
    agent: "general",
    model: "claude-sonnet-5-5",
    minutes: 35,
  },
  {
    id: "a7",
    name: "Proto: canvas comments on drafts",
    ws: "ws_proto",
    agent: "open-design-designer",
    model: "gemini-3.5-pro",
    minutes: 41,
  },
  {
    id: "a8",
    name: "Fix agent find_tools Portuguese search",
    ws: "ws_worqio",
    agent: "code_implementer",
    model: "kimi-k3",
    effort: "",
    minutes: 52,
  },
  {
    id: "a9",
    name: "Weekly dependency bump",
    agent: "general",
    model: "gpt-6.1-astra",
    effort: "medium",
    minutes: 64,
  },
  {
    id: "auto1",
    name: "Nightly: triage new GitHub issues",
    agent: "general",
    model: "claude-haiku-5-5",
    effort: "",
    minutes: 70,
  },
  {
    id: "a10",
    name: "Staging merge gate",
    ws: "ws_worqio",
    agent: "release-captain",
    kind: "always-on",
    model: "gpt-6.2-sol",
    effort: "high",
    minutes: 80,
  },
  {
    id: "a11",
    name: "Draft the v0.8.5 launch thread",
    agent: "docs-writer",
    model: "pi-agent-1",
    effort: "",
    minutes: 95,
  },
];

export const ACTIVE: readonly SessionPayload[] = ACTIVE_SPECS.map(session);

const ARCHIVE_SPECS: Spec[] = [
  // A finished thread: the root and everything under it are archived.
  {
    id: "r1",
    name: "Issue batch #2160–#2165: outside-collaborator bugs",
    agent: "orchestrator",
    archived: true,
    minutes: 360,
    children: 4,
    subagents: 3,
  },
  {
    id: "r1c1",
    name: "Fix #2160 Kanban card overflow",
    kind: "child",
    parent: "r1",
    agent: "code_implementer",
    archived: true,
    minutes: 361,
  },
  {
    id: "r1c2",
    name: "Fix #2161 composer paste of large images",
    kind: "child",
    parent: "r1",
    agent: "code_implementer",
    model: "gpt-6.2-sol",
    effort: "xhigh",
    archived: true,
    minutes: 362,
  },
  {
    id: "r1c3",
    name: "Fix #2163 stale model list after login",
    kind: "child",
    parent: "r1",
    agent: "code_implementer",
    archived: true,
    minutes: 363,
  },
  {
    id: "r1c4",
    name: "Fix #2165 terminal resize on split",
    kind: "child",
    parent: "r1",
    agent: "code_implementer",
    model: "claude-sonnet-5-5",
    archived: true,
    minutes: 364,
  },
  {
    id: "r1s1",
    name: "Find the files behind #2160",
    kind: "subagent",
    parent: "r1",
    model: "claude-haiku-5-5",
    effort: "",
    archived: true,
    minutes: 365,
  },
  {
    id: "r1s2",
    name: "Read the reporter's logs for #2163",
    kind: "subagent",
    parent: "r1",
    model: "claude-haiku-5-5",
    effort: "",
    archived: true,
    minutes: 366,
  },
  {
    id: "r1s3",
    name: "Check CI on the batch PRs",
    kind: "subagent",
    parent: "r1",
    model: "claude-sonnet-5-5",
    archived: true,
    minutes: 367,
  },
  {
    id: "r2",
    name: "Staging merge gate",
    ws: "ws_worqio",
    agent: "release-captain",
    archived: true,
    minutes: 370,
    children: 6,
  },
  ...[
    "Fix Agreements includeProjects filter",
    "Fix Acquisition Site ClickHouse 500ms timeout",
    "Fix Agents directory labels and hierarchy panel",
    "Fix PT-BR CLDR plural=one messages",
    "Fix Support AI Agent model_error and recall",
    "Fix API key scope 422 and raw English labels",
  ].map((name, index): Spec => ({
    id: `r2c${index + 1}`,
    name,
    kind: "child",
    parent: "r2",
    ws: "ws_worqio",
    agent: "code_implementer",
    archived: true,
    minutes: 371 + index,
  })),
  {
    id: "r3",
    name: "Build stage 03b staging seed for new modules",
    ws: "ws_worqio",
    agent: "code_implementer",
    model: "gpt-6.1-terra",
    archived: true,
    minutes: 380,
  },
  {
    id: "r4",
    name: "Diagnose /api/live/ws WebSocket failure in staging",
    ws: "ws_worqio",
    archived: true,
    minutes: 390,
    subagents: 2,
  },
  {
    id: "r4s1",
    name: "Grep the gateway timeouts",
    kind: "subagent",
    parent: "r4",
    ws: "ws_worqio",
    model: "claude-haiku-5-5",
    effort: "",
    archived: true,
    minutes: 391,
  },
  {
    id: "r4s2",
    name: "Compare nginx and Caddy configs",
    kind: "subagent",
    parent: "r4",
    ws: "ws_worqio",
    model: "claude-sonnet-5-5",
    archived: true,
    minutes: 392,
  },
  {
    id: "r5",
    name: "Proto: gallery comments pagination",
    ws: "ws_proto",
    agent: "open-design-designer",
    model: "gemini-3.5-pro",
    archived: true,
    minutes: 420,
  },
  // Archived children of a1, which still runs in the active list.
  {
    id: "a1c9",
    name: "main reds E1: flaky SQLite acceptance",
    kind: "child",
    parent: "a1",
    parentTitle: "Merge train and release: squash the pending PRs",
    agent: "code_implementer",
    archived: true,
    minutes: 25,
  },
  {
    id: "a1c8",
    name: "Bump the release notes template",
    kind: "child",
    parent: "a1",
    parentTitle: "Merge train and release: squash the pending PRs",
    agent: "docs-writer",
    model: "claude-sonnet-5-5",
    archived: true,
    minutes: 40,
  },
  {
    id: "a1s9",
    name: "List PRs merged since v0.8.4",
    kind: "subagent",
    parent: "a1",
    parentTitle: "Merge train and release: squash the pending PRs",
    model: "claude-haiku-5-5",
    effort: "",
    archived: true,
    minutes: 42,
  },
  // A subagent whose parent was deleted.
  {
    id: "o1",
    name: "Summarize the Kanban drag preview thread",
    kind: "subagent",
    parent: "gone",
    parentTitle: "",
    model: "claude-sonnet-5-5",
    archived: true,
    minutes: 500,
  },
];

export const ARCHIVED: readonly SessionPayload[] = ARCHIVE_SPECS.map(session);

/** Parents that are not archived but hold archived rows: read for context only. */
export const ARCHIVE_CONTEXT: readonly SessionPayload[] = ACTIVE.filter(item => item.id === "a1");

/** The flat archive the list shows today: every archived row is a root. */
export const ARCHIVED_TODAY: readonly SessionPayload[] = [...ARCHIVED].sort((left, right) =>
  right.updated_at.localeCompare(left.updated_at)
);

/** A long active list for the volume state: the same mix, repeated over the projects. */
export const VOLUME: readonly SessionPayload[] = Array.from({ length: 6 }, (_, round) =>
  ACTIVE_SPECS.flatMap(spec =>
    (spec.kind ?? "root") === "root"
      ? [
          session({
            ...spec,
            id: `${spec.id}-v${round}`,
            minutes: (spec.minutes ?? 30) + round * 120,
          }),
        ]
      : []
  )
).flat();
