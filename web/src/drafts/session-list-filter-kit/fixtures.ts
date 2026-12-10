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
import { ACTIVE_SPECS, ARCHIVE_SPECS, type Kind, type Spec } from "./fixture-specs";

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

const NOW = Date.now();
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString();

const LINEAGE_BASE = sessionFixtures.find(session => session.lineage)?.lineage;
if (!LINEAGE_BASE) throw new Error("Missing a session fixture with lineage");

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

/** What the Type filter reads: lineage, spawn role and the always-on instance. */
export function kindOf(item: SessionPayload): Kind {
  if (item.instance_id) return "always-on";
  if (item.lineage?.spawn_role === "subagent") return "subagent";
  if (item.lineage?.kind === "spawn") return "child";
  if (item.id.startsWith("auto")) return "automation";
  return "root";
}

export const ACTIVE: readonly SessionPayload[] = ACTIVE_SPECS.map(session);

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
