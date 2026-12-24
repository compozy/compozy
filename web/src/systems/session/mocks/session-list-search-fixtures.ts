import { HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import type { ProviderModelPayload } from "@/systems/model-catalog";
import { workspaceFixtures } from "@/systems/workspace/mocks";

import type { SessionPayload } from "../types";
import {
  sessionSearchFixtures,
  sessionSearchProjects,
  type SearchableSession,
} from "./session-search-fixtures";
import { sessionSearchHandler, type SessionSearchHandlerOptions } from "./session-search-handlers";

const MINUTE_MS = 60_000;
const NOW = Date.now();

/** The projects of the list, by the name that a group and a row show. */
export const sessionListSearchProjects: readonly { id: string; name: string }[] = [
  { id: sessionSearchProjects.compozy, name: "compozy" },
  { id: sessionSearchProjects.worqio, name: "worqio-platform" },
  { id: sessionSearchProjects.proto, name: "proto" },
];

const MODELS = {
  opus: ["claude", "claude-opus-5-5", "Opus 5.5"],
  fable: ["claude", "claude-fable-5-2", "Fable 5.2"],
  haiku: ["claude", "claude-haiku-5-5", "Haiku 5.5"],
  sol: ["codex", "gpt-6.2-sol", "GPT-6.2 Sol"],
  terra: ["codex", "gpt-6.1-terra", "GPT-6.1 Terra"],
  astra: ["codex", "gpt-6.1-astra", "GPT-6.1 Astra"],
  gemini: ["agy", "gemini-3.5-pro", "Gemini 3.5 Pro"],
  kimi: ["opencode", "kimi-k3", "Kimi K3"],
  pi: ["pi", "pi-agent-1", "Pi Agent 1"],
} as const;

/** The names of the models that the rows show. */
export const sessionListSearchModels: ProviderModelPayload[] = Object.values(MODELS).map(
  ([provider_id, model_id, display_name]) => ({
    provider_id,
    model_id,
    display_name,
    availability_state: "available_live",
    available: true,
    curated: true,
    deprecated: false,
    featured: false,
    hidden: false,
    stale: false,
    sources: [],
  })
);

type RowFacts = Partial<Omit<SessionPayload, "runtime">> & {
  model?: keyof typeof MODELS;
  effort?: string;
};

function listed(
  session: SessionPayload,
  { model = "opus", effort = "high", ...facts }: RowFacts
): SessionPayload {
  const [provider, modelId] = MODELS[model];
  return {
    ...session,
    pull_request: null,
    linked_work: null,
    ...facts,
    runtime: {
      ...session.runtime,
      effective: { provider, model: modelId, reasoning_effort: effort },
    },
  };
}

/** How the list shows the sessions of the shared search fixtures. */
const FOUND: Readonly<Record<string, RowFacts>> = {
  "search-raise": { model: "sol", effort: "xhigh" },
  "search-runbook": { model: "terra" },
  "search-gate": { model: "sol" },
  "search-gallery": { model: "gemini" },
  "search-merge": {
    children: { total: 3, done: 3, in_review: 0, needs_you: 0, waiting: 0, working: 0 },
    subagent_summary: { total: 2, live: 0, failed: 0, attention: 0, most_urgent: "" },
  },
};

const TEMPLATE = sessionSearchFixtures[0]!.session;

/** A session that a text finds only when `messages` says so. */
function more(
  id: string,
  name: string,
  minutes: number,
  facts: RowFacts,
  messages: SearchableSession["messages"] = []
): SearchableSession {
  const at = (age: number) => new Date(NOW - age * MINUTE_MS).toISOString();
  return {
    session: listed(
      {
        ...TEMPLATE,
        id,
        name,
        workspace_id: sessionSearchProjects.compozy,
        agent_name: "general",
        badge: "done",
        state: "stopped",
        later: undefined,
        created_at: at(minutes + 40),
        updated_at: at(minutes),
      },
      facts
    ),
    messages,
  };
}

/** Every session of the list, with what was said in it. */
const sessionListSearchFixtures: readonly SearchableSession[] = [
  ...sessionSearchFixtures.map(({ session, messages }) => ({
    session: listed(session, FOUND[session.id] ?? {}),
    messages,
  })),
  more("search-maestro", "Maestro", 1, {
    agent_name: "orchestrator",
    badge: "running",
    state: "active",
  }),
  more(
    "search-review",
    "Review PR #2167: accumulating load more",
    26,
    { agent_name: "reviewer", model: "terra" },
    [
      {
        sequence: 6,
        author: "operator",
        at: new Date(NOW - 26 * MINUTE_MS).toISOString(),
        text: "Check if load more keeps the scroll position when a new page arrives.",
      },
    ]
  ),
  more("search-filters", "Spec: session filters by model, type and agent", 33, {
    agent_name: "spec_conductor",
    model: "fable",
    children: { total: 2, done: 2, in_review: 0, needs_you: 0, waiting: 0, working: 0 },
  }),
  more("search-bump", "Weekly dependency bump", 64, { model: "astra", effort: "medium" }),
  more("search-nightly", "Nightly: triage new GitHub issues", 70, { model: "haiku", effort: "" }),
  more("search-thread", "Draft the v0.8.5 launch thread", 95, {
    agent_name: "docs-writer",
    model: "pi",
    effort: "",
  }),
  more("search-migration", "Fix migration 0385 FORCE RLS zero-row update", 12, {
    workspace_id: sessionSearchProjects.worqio,
    agent_name: "code_implementer",
    model: "sol",
    effort: "xhigh",
  }),
  more("search-hotkeys", "Fix useHotkeys circular init crash and staging UI polish", 18, {
    workspace_id: sessionSearchProjects.worqio,
    agent_name: "code_implementer",
  }),
  more("search-tools", "Fix agent find_tools Portuguese search", 52, {
    workspace_id: sessionSearchProjects.worqio,
    agent_name: "code_implementer",
    model: "kimi",
    effort: "",
  }),
  more("search-canvas", "Proto: canvas comments on drafts", 41, {
    workspace_id: sessionSearchProjects.proto,
    agent_name: "open-design-designer",
    model: "gemini",
  }),
];

/** `exclude` hides the flagged rows, `only` keeps them alone, and `include` keeps every row. */
function inPopulation(mode: string | null | undefined, flagged: boolean): boolean {
  if (mode === "include") return true;
  return mode === "only" ? flagged : !flagged;
}

/** The sessions of a shelf, the newest first. */
export function sessionListSearchPopulationFixture(
  archive: string | null | undefined,
  later: string | null | undefined
): SessionPayload[] {
  return sessionListSearchFixtures
    .map(({ session }) => session)
    .filter(
      session =>
        inPopulation(archive, session.archived_at != null) &&
        inPopulation(later, session.later != null)
    )
    .sort((left, right) => right.updated_at.localeCompare(left.updated_at));
}

/** The sessions of one read. The linked computer has none, so only its version matters. */
function readSessions(request: Request): SessionPayload[] {
  const { pathname, searchParams: query } = new URL(request.url);
  if (pathname.startsWith("/c/")) return [];
  const words = (query.get("q") ?? "").toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const workspaceId = query.get("workspace_id");
  // The list reads its pins apart from its groups. No session here has a pin.
  if (query.get("pinned") === "only") return [];
  return sessionListSearchPopulationFixture(query.get("archive"), query.get("later")).filter(
    session =>
      (!workspaceId || session.workspace_id === workspaceId) &&
      words.every(word => (session.name ?? "").toLocaleLowerCase().includes(word))
  );
}

function facets(all: number) {
  return {
    all,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: all },
    finished: all,
    idle: all,
    instances_needing_attention: 0,
    needs_you: 0,
    terminal_approvals: 0,
    working: 0,
  };
}

/** The list, its counts and its search, over the same sessions. */
export function sessionListSearchHandlers(
  options: Omit<SessionSearchHandlerOptions, "sessions"> = {}
) {
  return [
    sessionSearchHandler({ ...options, sessions: sessionListSearchFixtures }),
    compozyApiMock.get("/api/sessions", ({ request }) => {
      const sessions = readSessions(request);
      return HttpResponse.json({
        sessions,
        page: { has_more: false, limit: 100, total: sessions.length },
      });
    }),
    compozyApiMock.get("/api/sessions/facets", ({ request }) => {
      const sessions = readSessions(request);
      return HttpResponse.json({
        facets: facets(sessions.length),
        by_workspace: sessionListSearchProjects.map(({ id }) => ({
          workspace_id: id,
          facets: facets(sessions.filter(session => session.workspace_id === id).length),
        })),
        by_profile: [],
        later: 0,
      });
    }),
    // A list of several computers reads the labels of each one.
    compozyApiMock.get("/api/session-labels", () =>
      HttpResponse.json({ revision: "c0", groups: [], labels: [] })
    ),
  ];
}

const PROJECT_NAMES = new Map(sessionListSearchProjects.map(({ id, name }) => [id, name]));

/** The project catalog, with the names that the list shows. */
export const sessionListSearchWorkspacesHandler = compozyApiMock.get("/api/workspaces", () =>
  HttpResponse.json({
    workspaces: workspaceFixtures.map(workspace => ({
      ...workspace,
      name: PROJECT_NAMES.get(workspace.id) ?? workspace.name,
    })),
  })
);
