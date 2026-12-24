/**
 * Makes cases the way an operator's daemon does: an always-on agent, a heartbeat source script,
 * a manual check and a pick. Nothing writes the database.
 */
import { chmod, mkdir, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { expect, type Page } from "@playwright/test";

import type { BrowserRuntime, WorkspacePayload } from "./runtime";
import { ensureProjectWorkspace } from "./workspace";

export const caseFixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_case_tracking_fixture.json"
);

/** The runtime seed of the named mock agents; a watcher stays on, a worker is called. */
export const caseAgents = (...names: ("case-watch" | "case-worker" | "case-asker")[]) => ({
  seed: {
    mockAgents: names.map(name => ({
      fixturePath: caseFixturePath,
      fixtureAgent: name,
      agentName: name,
      ...(name === "case-worker" ? {} : { kind: "always_on" as const }),
    })),
  },
});

export interface SourceItem {
  key: string;
  title: string;
  url?: string;
  status?: "open" | "resolved";
}

/** A source is a script of the agent. `items: null` makes it a source that always fails. */
export interface Source {
  id: string;
  items: SourceItem[] | null;
}

export async function openWorkspace(page: Page, runtime: BrowserRuntime) {
  await ensureProjectWorkspace(page, runtime);
  const workspace: WorkspacePayload | null =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("A case walk requires a seeded workspace");
  return workspace;
}

function policy(sources: readonly Source[]) {
  const declared = sources.map(source => `    - id: ${source.id}\n      script: ${source.id}`);
  return [
    "---",
    "version: 1",
    "context:",
    "  include: []",
    "  sources:",
    ...declared,
    "---",
    "Report a useful finding.",
    "",
  ].join("\n");
}

/** Writes the heartbeat of a seeded agent, approves its scripts and creates its instance. */
export async function startWatcher(
  runtime: BrowserRuntime,
  workspaceId: string,
  agent: string,
  sources: readonly Source[]
): Promise<string> {
  if (!runtime.paths) throw new Error("A case walk requires a launch-mode runtime");
  const agentDir = path.join(runtime.paths.homeDir, "agents", agent);
  await mkdir(path.join(agentDir, "sources"), { recursive: true });
  await writeFile(path.join(agentDir, "HEARTBEAT.md"), policy(sources), "utf8");
  for (const source of sources) {
    const output = JSON.stringify({ items: source.items ?? [] });
    const body = source.items ? `printf '%s' '${output}'` : "echo 'alerts are down' >&2\nexit 1";
    const script = path.join(agentDir, "sources", source.id);
    await writeFile(script, `#!/bin/sh\n${body}\n`, "utf8");
    await chmod(script, 0o700);
  }
  const scope = `?workspace_id=${encodeURIComponent(workspaceId)}`;
  const catalog = await runtime.requestJSON<{ scripts: { name: string; sha256: string }[] }>(
    `/api/agents/${agent}/heartbeat/sources${scope}`
  );
  for (const { name, sha256 } of catalog.scripts) {
    await runtime.requestJSON(`/api/agents/${agent}/heartbeat/scripts/${name}/approve${scope}`, {
      method: "POST",
      body: JSON.stringify({ sha256 }),
    });
  }
  const { instance } = await runtime.requestJSON<{ instance: { id: string } }>(
    "/api/agent-instances",
    { method: "POST", body: JSON.stringify({ agent, workspace: workspaceId }) }
  );
  return instance.id;
}

/** One manual check. A gate, such as a busy main session, records nothing. */
export async function checkNow(runtime: BrowserRuntime, instanceId: string) {
  return await runtime.requestJSON<{ gate?: string; occurrence_id?: string }>(
    `/api/agent-instances/${instanceId}/check`,
    { method: "POST", body: "{}" }
  );
}

interface CaseRead {
  id: string;
  title: string;
  state: string;
  counts: { failures: number };
  steps: {
    attempts: { status: string; session?: { session_id?: string; agent_name?: string } }[];
  }[];
}

export const readCase = (runtime: BrowserRuntime, id: string) =>
  runtime.requestJSON<CaseRead>(`/api/cases/${id}`);

/** The check records the signal, so the case exists before any agent answers. */
export async function openCase(runtime: BrowserRuntime, instanceId: string, title: string) {
  await expect
    .poll(async () => (await checkNow(runtime, instanceId)).occurrence_id ?? "")
    .not.toBe("");
  let id = "";
  await expect
    .poll(async () => {
      const { cases } = await runtime.requestJSON<{ cases: { id: string; title: string }[] }>(
        "/api/cases?stage=all"
      );
      id = cases.find(item => item.title === title)?.id ?? "";
      return id;
    })
    .not.toBe("");
  return id;
}

/** Accepts the proposal of the triage, which queues its title to the agent's main session. */
export async function pickProposal(runtime: BrowserRuntime, instanceId: string) {
  let reportId = "";
  await expect
    .poll(async () => {
      const { reports } = await runtime.requestJSON<{
        reports: { id: string; proposals: unknown[] }[];
      }>(`/api/agent-instances/${instanceId}/reports`);
      reportId = reports.find(report => report.proposals.length > 0)?.id ?? "";
      return reportId;
    })
    .not.toBe("");
  await runtime.requestJSON(`/api/agent-instances/${instanceId}/reports/${reportId}/pick`, {
    method: "POST",
    body: JSON.stringify({ proposal: 0 }),
  });
}
