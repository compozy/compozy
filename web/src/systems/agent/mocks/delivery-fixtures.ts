import { HttpResponse, type HttpHandler } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import type { AgentDeliveriesResponse, AgentDelivery, AgentDeliverySource } from "../types";

export const DELIVERIES_NOW = "2026-11-20T12:00:00Z";
const DAY_MS = 86_400_000;

export function deliverySourceFixture(
  overrides: Partial<AgentDeliverySource> = {}
): AgentDeliverySource {
  return {
    agent: "triage",
    at: "2026-11-19T10:00:00Z",
    profile_id: "default",
    proof: "proven",
    session_deleted: false,
    session_id: "sess-report",
    session_title: "Write the weekly report",
    title: "Weekly report",
    turn_id: "turn-1",
    workspace_id: "ws-compozy",
    workspace_name: "compozy",
    ...overrides,
  };
}

export function deliveryFixture(overrides: Partial<AgentDelivery> = {}): AgentDelivery {
  const sources = overrides.sources ?? [deliverySourceFixture()];
  return {
    id: "file:weekly",
    kind: "report",
    title: "Weekly report",
    ref: "docs/weekly.md",
    proof: "proven",
    first_at: "2026-11-19T10:00:00Z",
    last_at: "2026-11-19T10:00:00Z",
    file_state: "unchanged",
    session_count: sources.length,
    sources,
    ...overrides,
  };
}

/** Newest first, as the daemon orders them. */
export const deliveriesFixture: readonly AgentDelivery[] = [
  deliveryFixture({
    id: "pr:acme/app#42",
    kind: "pull_request",
    title: "Retry the upload",
    ref: "https://github.com/acme/app/pull/42",
    file_state: undefined,
    pr_state: "merged",
    observed_at: "2026-11-20T11:00:00Z",
    last_at: "2026-11-20T09:00:00Z",
    sources: [
      deliverySourceFixture({
        at: "2026-11-20T09:00:00Z",
        session_id: "sess-review",
        session_title: "Answer the review",
      }),
      deliverySourceFixture({
        at: "2026-11-19T09:00:00Z",
        session_id: "sess-upload",
        session_title: "Fix the upload",
        workspace_id: "",
        workspace_name: "Global",
      }),
    ],
  }),
  deliveryFixture(),
  deliveryFixture({
    id: "file:notes",
    kind: "file",
    title: "notes.txt",
    ref: "tmp/notes.txt",
    file_state: "missing",
    last_at: "2026-11-10T10:00:00Z",
    sources: [
      deliverySourceFixture({
        at: "2026-11-10T10:00:00Z",
        session_deleted: true,
        session_id: undefined,
        session_title: "Collect the notes",
      }),
    ],
  }),
  deliveryFixture({
    id: "file:plan",
    title: "Migration plan",
    ref: "docs/plan.md",
    proof: "declared",
    file_state: "unavailable",
    last_at: "2026-11-08T10:00:00Z",
    sources: [deliverySourceFixture({ at: "2026-11-08T10:00:00Z", proof: "declared" })],
  }),
];

/** Answers as the daemon does: it filters the full list first, then counts it, then cuts the page. */
export function deliveriesResponse(
  url: URL,
  all: readonly AgentDelivery[] = deliveriesFixture
): AgentDeliveriesResponse {
  const kind = url.searchParams.get("kind");
  const proof = url.searchParams.get("proof");
  const days = { "7d": 7, "30d": 30 }[url.searchParams.get("since") ?? ""];
  const from = days ? Date.parse(DELIVERIES_NOW) - days * DAY_MS : 0;
  const limit = Number(url.searchParams.get("limit") ?? 50);
  const start = Number(url.searchParams.get("cursor") ?? 0);
  const rows = all.filter(
    row =>
      (!kind || row.kind === kind) &&
      (!proof || row.proof === proof) &&
      Date.parse(row.last_at) >= from
  );
  const confirmed = rows.filter(row => row.proof === "proven").length;
  return {
    items: rows.slice(start, start + limit),
    total: rows.length,
    confirmed,
    declared: rows.length - confirmed,
    files_since: "2026-11-04T12:00:00Z",
    labels: {
      proven: "Confirmed",
      declared: "Stated by the agent",
      unavailable: "Could not verify the file.",
    },
    limit,
    ...(start + limit < rows.length ? { next_cursor: String(start + limit) } : {}),
  };
}

export const deliveryHandlers: HttpHandler[] = [
  compozyApiMock.get("/api/agents/{name}/deliveries", ({ request }) =>
    HttpResponse.json(deliveriesResponse(new URL(request.url)))
  ),
];
