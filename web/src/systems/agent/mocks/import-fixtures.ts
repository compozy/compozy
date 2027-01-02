import { HttpResponse, type HttpHandler } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import type {
  AgentImportItem,
  AgentImportPlan,
  AgentImportResult,
  AgentImportSources,
} from "../types";

export const importSourcesFixture: AgentImportSources = {
  computer: "studio",
  sources: [
    { id: "src-atlas", name: "Atlas", product: "hermes" },
    { id: "src-main", name: "main", product: "openclaw" },
  ],
  unreadable: [],
};

export function importItemFixture(overrides: Partial<AgentImportItem> = {}): AgentImportItem {
  return {
    id: "note-1",
    kind: "note",
    title: "Release day",
    entered: true,
    selected: true,
    selectable: true,
    reason: "included",
    secret_lines: 0,
    text: "- 2026-11-02 · general · Releases go out on Tuesday.",
    ...overrides,
  };
}

const refused = { entered: false, selected: false, selectable: false, text: undefined };
const optional = { entered: false, selected: false };

export const importItemsFixture: readonly AgentImportItem[] = [
  importItemFixture({
    id: "instructions",
    kind: "instructions",
    title: "AGENTS.md",
    text: "Keep the release calm.\nAsk before you tag.",
    secret_lines: 2,
  }),
  importItemFixture(),
  importItemFixture({
    id: "routine-1",
    kind: "routine",
    title: "Morning triage",
    text: "Read the new issues.",
    schedule: { mode: "cron", expr: "0 9 * * *", timezone: "UTC" },
  }),
  importItemFixture({
    id: "note-2",
    title: "Old host",
    text: "- 2025-01-02 · general · The old staging host.",
    reason: "memory_limit",
    ...optional,
  }),
  importItemFixture({
    id: "skill-1",
    kind: "skill",
    title: "wipe-disk",
    text: "Remove every file.",
    reason: "critical",
    rule: "rm -rf",
    ...optional,
    selectable: false,
  }),
  importItemFixture({
    id: "routine-2",
    kind: "routine",
    title: "Watch the queue",
    reason: "script",
    ...refused,
  }),
  importItemFixture({
    id: "credentials",
    kind: "excluded",
    title: "credentials",
    reason: "credentials",
    ...refused,
  }),
];

export function importPlanFixture(overrides: Partial<AgentImportPlan> = {}): AgentImportPlan {
  return {
    id: "plan-1",
    digest: "digest-1",
    agent: "atlas",
    source: importSourcesFixture.sources[0]!,
    items: [...importItemsFixture],
    secret_lines: 2,
    expires_at: "2027-01-01T12:30:00Z",
    ...overrides,
  };
}

export const importResultFixture: AgentImportResult = {
  agent: "atlas",
  created: true,
  paused_routines: 2,
  failed_routines: [],
  source_may_still_run: true,
};

export const importHandlers: HttpHandler[] = [
  compozyApiMock.get("/api/agent-imports/sources", () => HttpResponse.json(importSourcesFixture)),
  compozyApiMock.post("/api/agent-imports/plans", () => HttpResponse.json(importPlanFixture())),
  compozyApiMock.post("/api/agent-imports/plans/{id}/apply", () =>
    HttpResponse.json(importResultFixture)
  ),
];
