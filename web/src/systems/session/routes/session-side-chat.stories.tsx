import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse, type HttpHandler } from "msw";

import { storyAgentNames, storySessionIds, storyWorkspaceIds } from "@/storybook/fintech-scenario";
import { storybookMswParameters } from "@/storybook/msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";
import type { SessionSideItem } from "@/systems/session/adapters/session-side-api";
import type { SubagentPayload } from "@/systems/session/adapters/subagent-api";
import { sessionFixtures, sessionTranscriptFixture } from "@/systems/session/mocks";
import {
  sessionMCPAllReadyFixture,
  sessionMCPSummaryFixture,
} from "@/systems/session/mocks/session-mcp-fixtures";
import {
  sideChatArchivedFixture,
  sideChatItemFixture,
  sideChatLongListFixture,
} from "@/systems/session/mocks/side-chat-fixtures";
import type { SessionPayload, TranscriptMessage } from "@/systems/session/types";

import {
  subagentGroupRoster,
  subagentGroupTranscript,
} from "../components/assistant-ui/stories/session-thread-story-subagents";
import { transcriptPayload } from "../components/assistant-ui/stories/session-thread-story-transcripts";

const workspaceId = storyWorkspaceIds.risk;
const mainId = storySessionIds.fraud;
const mainRoute = `/agents/${storyAgentNames.fraud}/sessions/${mainId}`;
/** The main session as a promptable user session with ready MCP servers, so every composer is live. */
const mainSession: SessionPayload = {
  ...sessionFixtures.find(session => session.id === mainId)!,
  type: "user",
  mcp_summary: sessionMCPSummaryFixture(sessionMCPAllReadyFixture),
};

const side = (overrides: Partial<SessionSideItem> & Pick<SessionSideItem, "id" | "name">) =>
  sideChatItemFixture({ agent_name: mainSession.agent_name, ...overrides });

/** Four open side chats: one delegated three subagents, one waits on a permission. */
const openSides: SessionSideItem[] = [
  side({
    id: "sess-side-webhooks",
    name: "Check the webhook retries before v2",
    owned_subagent_count: 3,
    updated_at: "2026-11-19T15:06:00Z",
  }),
  side({
    id: "sess-side-ledger",
    name: "Can we drop the legacy ledger loader?",
    pending_permission_count: 1,
    badge: "waiting-for-auth",
    updated_at: "2026-11-19T15:05:12Z",
  }),
  side({
    id: "sess-side-chargeback",
    name: "Why do chargebacks retry twice?",
    prompting: true,
    badge: "running",
    updated_at: "2026-11-19T15:04:40Z",
  }),
  side({
    id: "sess-side-compact",
    name: "What does compactReplay do?",
    state: "stopped",
    badge: "stopped",
    updated_at: "2026-11-19T13:44:51Z",
  }),
];

const closedSides: SessionSideItem[] = [
  { ...sideChatArchivedFixture, agent_name: mainSession.agent_name },
  side({
    id: "sess-side-closed-fees",
    name: "Partner bank fee table",
    state: "stopped",
    badge: "stopped",
    archived_at: "2026-11-19T11:20:00Z",
    updated_at: "2026-11-19T11:20:00Z",
  }),
];

const sideTranscript: TranscriptMessage[] = [
  {
    id: "side-ask",
    role: "user",
    parts: [{ type: "text", text: "Why do chargebacks retry twice?", state: "done" }],
  },
  {
    id: "side-reply",
    role: "assistant",
    parts: [
      {
        type: "text",
        state: "done",
        text: "The dispute webhook and the nightly reconciler both enqueue a retry. The reconciler should skip disputes that already have a pending retry.",
      },
    ],
  },
];

/** The lineage fields every child session carries; these children ask for nothing special. */
const lineageDefaults = {
  auto_stop_on_parent: false,
  notify_creator: false,
  permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
  spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
};

function sidePayload(item: SessionSideItem): SessionPayload {
  return {
    ...mainSession,
    id: item.id,
    name: item.name,
    state: item.state,
    badge: item.badge,
    archived_at: item.archived_at,
    lineage: {
      kind: "side",
      parent_session_id: mainId,
      root_session_id: mainId,
      spawn_depth: 0,
      ...lineageDefaults,
    },
  } as SessionPayload;
}

/** A delegated subagent's child session, spawned by the first side chat. */
function subagentSession(id: string, title: string): SessionPayload {
  return {
    ...mainSession,
    id,
    name: title,
    type: "spawned",
    badge: "running",
    lineage: {
      kind: "spawn",
      parent_session_id: openSides[0]!.id,
      root_session_id: mainId,
      spawn_depth: 1,
      ...lineageDefaults,
    },
  } as SessionPayload;
}

function subagentTranscript(task: string, progress: string): TranscriptMessage[] {
  return [
    { id: `${task}-ask`, role: "user", parts: [{ type: "text", text: task, state: "done" }] },
    {
      id: `${task}-reply`,
      role: "assistant",
      parts: [
        {
          type: "text",
          state: "done",
          text:
            progress ||
            "Reading the webhook handler and its retry queue. The idempotency key covers the charge but not the refund path.",
        },
      ],
    },
  ];
}

const stream = new TextEncoder();

function sideStream(session: SessionPayload, transcript: TranscriptMessage[]) {
  const roster: SubagentPayload[] =
    session.id === openSides[0]!.id
      ? subagentGroupRoster.map(row => ({ ...row, parent_session_id: session.id }))
      : [];
  const frames = [
    [
      "transcript_snapshot",
      {
        ...transcriptPayload(transcript),
        reset: false,
        session_id: session.id,
        workspace_id: workspaceId,
      },
    ],
    ["subagents_snapshot", { session_id: session.id, subagents: roster }],
  ] as const;
  const body = frames
    .map(([event, data]) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`)
    .join("");
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(stream.encode(body));
      },
    }),
    { headers: { "Content-Type": "text/event-stream", "Cache-Control": "no-cache" } }
  );
}

/**
 * The daemon for one story: the main session keeps the default fixtures; the side chats, their
 * transcripts and the delete route answer here. The first delete refuses with
 * `409 session_side_family_changed` and the next list read counts one more subagent.
 */
function sideChatHandlers(sides: SessionSideItem[]): HttpHandler[] {
  const familyGrew = new Set<string>();
  const byId = new Map([...sides, ...closedSides].map(item => [item.id, item]));
  const listed = () =>
    sides.map(item =>
      familyGrew.has(item.id)
        ? {
            ...item,
            owned_subagent_count: item.owned_subagent_count + 1,
            delete_family_revision: `${item.delete_family_revision}-grown`,
          }
        : item
    );
  const transcriptFor = (id: string) =>
    id === sides[0]?.id ? subagentGroupTranscript : sideTranscript;
  return [
    http.get("*/api/workspaces/:workspaceId/sessions/:sessionId/sides", ({ request }) => {
      const archived = new URL(request.url).searchParams.get("archived") === "true";
      return HttpResponse.json({ sides: archived ? [...listed(), ...closedSides] : listed() });
    }),
    http.delete("*/api/workspaces/:workspaceId/sessions/:sessionId/sides/:sideId", ({ params }) => {
      const id = String(params.sideId);
      familyGrew.add(id);
      return HttpResponse.json(
        {
          error: "The side chat changed since it was read.",
          code: "session_side_family_changed",
        },
        { status: 409 }
      );
    }),
    // One concrete route per side chat, so every other session keeps the default fixtures.
    ...[...byId.values()].flatMap(item => {
      const session = sidePayload(item);
      const transcript = transcriptFor(item.id);
      const scoped = `*/api/workspaces/${workspaceId}/sessions/${item.id}`;
      return [
        http.get(`*/api/sessions/${item.id}`, () => HttpResponse.json({ session })),
        http.get(scoped, () => HttpResponse.json({ session })),
        http.get(`${scoped}/transcript`, () => HttpResponse.json(transcriptPayload(transcript))),
        http.get(`${scoped}/goal`, () => HttpResponse.json({ goal: null })),
        http.get(`${scoped}/clarifications`, () => HttpResponse.json({ clarifications: [] })),
      ];
    }),
    http.get(`*/api/sessions/${mainId}`, () => HttpResponse.json({ session: mainSession })),
    http.get(`*/api/workspaces/${workspaceId}/sessions/${mainId}`, () =>
      HttpResponse.json({ session: mainSession })
    ),
    http.get("*/api/voice", () =>
      HttpResponse.json({ enabled: true, max_bytes: 25 * 1024 * 1024, language: "" })
    ),
    // The first side chat's subagents: the drill-in reads each child session.
    ...subagentGroupRoster.flatMap(row => {
      const id = row.child_session_id!;
      const session = subagentSession(id, row.title);
      const transcript = subagentTranscript(row.title, row.progress || row.result_preview);
      const scoped = `*/api/workspaces/${workspaceId}/sessions/${id}`;
      return [
        http.get(`*/api/sessions/${id}`, () => HttpResponse.json({ session })),
        http.get(scoped, () => HttpResponse.json({ session })),
        http.get(`${scoped}/transcript`, () => HttpResponse.json(transcriptPayload(transcript))),
        http.get(`${scoped}/stream`, () => sideStream(session, transcript)),
        http.get(`${scoped}/goal`, () => HttpResponse.json({ goal: null })),
        http.get(`${scoped}/clarifications`, () => HttpResponse.json({ clarifications: [] })),
      ];
    }),
    // The live routes every session in this window reads.
    http.get("*/api/workspaces/:workspaceId/sessions/:sessionId/stream", ({ params }) => {
      const id = String(params.sessionId);
      const item = byId.get(id);
      if (item) return sideStream(sidePayload(item), transcriptFor(id));
      return id === mainId ? sideStream(mainSession, sessionTranscriptFixture) : undefined;
    }),
    http.get("*/api/workspaces/:workspaceId/sessions/:sessionId/prompt/queue", () =>
      HttpResponse.json({ inputs: [], queue: { cap: 10, entries: 0 } })
    ),
    http.get("*/api/workspaces/:workspaceId/sessions/:sessionId/commands", () =>
      HttpResponse.json({ commands: [] })
    ),
    http.get("*/api/workspaces/:workspaceId/sessions/:sessionId/transcript/outline", () =>
      HttpResponse.json({ entries: [] })
    ),
  ];
}

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/session/routes/SideChat",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The side chat drawer in the real session window. Open Side chats from the session actions menu to see the drawer: its single-row header, the switcher, a new draft, the delete confirmation (the first delete refuses with a family change), a subagent drill-in from the first side chat, and the closed side chats.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Four open side chats and two closed ones. */
export const SideChats: Story = {
  args: {},
  parameters: {
    ...appRouteParameters(mainRoute),
    ...storybookMswParameters({ session: sideChatHandlers(openSides) }),
  },
  render: () => <StorybookWorkspaceSetup workspaceId={workspaceId} />,
};

/** Twenty-four open side chats: the switcher scrolls and filters by name. */
export const ManySideChats: Story = {
  args: {},
  parameters: {
    ...appRouteParameters(mainRoute),
    ...storybookMswParameters({
      session: sideChatHandlers(
        sideChatLongListFixture.map(item => ({ ...item, agent_name: mainSession.agent_name }))
      ),
    }),
  },
  render: () => <StorybookWorkspaceSetup workspaceId={workspaceId} />,
};
