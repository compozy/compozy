import { randomUUID } from "node:crypto";
import { mkdtempSync, writeFileSync } from "node:fs";
import { rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import type { Page } from "@playwright/test";

import { toolOutput, type BrowserAgent } from "../fixtures/browser-agent";
import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "../fixtures/hosted-mcp";
import { sessionWindow, windowID } from "../fixtures/os-navigation";
import type { BrowserRuntime } from "../fixtures/runtime";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { expect } from "../fixtures/test";

// A subagent of these walks is a real delegation: the parent calls `compozy__subagent_delegate`.
const fixtureDirectory = mkdtempSync(path.join(os.tmpdir(), "compozy-browser-walk-"));
const tasks = [1, 2, 3];

const holdText = "hold browser turn";
const finishFile = (agentName: string, task: number) =>
  path.join(fixtureDirectory, `${agentName}-${task}.finish`);
const taskText = (task: number) => `Browser task ${task}`;

function parentFixture(name: string) {
  return {
    name,
    provider: "acpmock",
    permissions: "approve-all",
    prompt: "You delegate work in the Browser.",
    turns: [
      {
        name: "hold",
        match: { turn_source: "user", user_text: holdText },
        steps: [
          { kind: "assistant", text: "browser agent ready" },
          { kind: "driver_control", driver_control: { action: "block_until_cancel" } },
        ],
      },
      {
        name: "subagent-result",
        match: { turn_source: "synthetic" },
        steps: [{ kind: "assistant", text: "Subagent result received." }],
      },
    ],
  };
}

function workerFixture(name: string) {
  return {
    name,
    provider: "acpmock",
    permissions: "approve-all",
    prompt: "You work in the Browser of your parent session.",
    turns: tasks.map(task => ({
      name: `task-${task}`,
      match: { user_text_contains: taskText(task) },
      steps: [
        { kind: "assistant", text: `${taskText(task)} started.` },
        {
          kind: "command_exec",
          tool_call_id: `task-${task}`,
          title: "Work in the Browser",
          command: "sh",
          args: [
            "-c",
            'until [ -e "$1" ]; do sleep 0.2; done',
            "browser-task",
            finishFile(name, task),
          ],
          expect_exit_code: 0,
        },
        { kind: "assistant", text: `${taskText(task)} done.` },
      ],
    })),
  };
}

/** Each agent has one session in a test, because its diagnostics name the tools of the first one. */
export function browserSubagentRuntimeOptions(agents: { parents: string[]; workers: string[] }) {
  const fixturePath = path.join(fixtureDirectory, `${randomUUID()}.json`);
  const fixtures = [...agents.parents.map(parentFixture), ...agents.workers.map(workerFixture)];
  writeFileSync(fixturePath, JSON.stringify({ version: 2, agents: fixtures }));
  return {
    chromium: true,
    seed: { mockAgents: fixtures.map(({ name }) => ({ fixturePath, fixtureAgent: name })) },
  };
}

type BrowserToolCall = BrowserAgent["call"];

export interface BrowserSubagent {
  subagentId: string;
  sessionId: string;
  /** The title of the delegation. It is the name of the subagent on each surface. */
  name: string;
  /** Calls a Browser tool as this subagent. */
  call: BrowserToolCall;
  /** Opens a page and returns its tab id. */
  open(url: string, options?: { reveal: boolean }): Promise<string>;
  /** Ends the current task. The daemon settles the subagent as completed. */
  finish(): Promise<void>;
  /** Gives a settled subagent more work, as the operator does in its conversation. */
  startTask(): Promise<void>;
}

export interface DelegatingAgent extends BrowserAgent {
  delegate(workerName: string, title: string): Promise<BrowserSubagent>;
}

// The client of the protocol stops a call after 60 seconds. A sign-in waits for the operator.
const callOptions = { timeout: 900_000 };

async function hostedTools(runtime: BrowserRuntime, agentName: string) {
  if (!runtime.paths) throw new Error("A Browser walk requires a launch-mode runtime.");
  return connectHostedMcpClient(
    await readHostedMcpDescriptor(
      path.join(runtime.paths.homeDir, "logs", "acpmock", `${agentName}.jsonl`)
    )
  );
}

function browserTools({ client }: HostedMcpConnection): Pick<BrowserSubagent, "call" | "open"> {
  const call: BrowserToolCall = (tool, args) =>
    client.callTool({ name: `compozy__browser_${tool}`, arguments: args }, undefined, callOptions);
  return {
    call,
    open: async (url, { reveal } = { reveal: false }) => {
      const { tab_id } = toolOutput<{ tab_id: string }>(await call("open", { url, reveal }));
      return tab_id;
    },
  };
}

interface SubagentRow {
  subagent_id: string;
  status: string;
  child_activity?: string;
}

/** Shows a session whose turn does not end, so its agent can delegate at any time. */
export async function startDelegatingAgent(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  agentName: string,
  name: string
): Promise<DelegatingAgent> {
  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspaceId, name }),
  });
  await page.goto(runtime.url(`/agents/${agentName}/sessions/${session.id}`), {
    waitUntil: "domcontentloaded",
  });
  const window = sessionWindow(page, session.id);
  await expect(window).toBeVisible();
  const { composerTextarea: composer } = sessionWindowSelectors(window, page);
  await composer.fill(holdText);
  await composer.press("Enter");
  await expect(window.getByText("browser agent ready")).toBeVisible();
  const connection = await hostedTools(runtime, agentName);
  const connections = [connection];

  async function rowOf(subagentId: string): Promise<SubagentRow | undefined> {
    const { subagents } = await runtime.requestJSON<{ subagents: SubagentRow[] }>(
      `/api/workspaces/${workspaceId}/sessions/${session.id}/subagents?origin=delegated`
    );
    return subagents.find(row => row.subagent_id === subagentId);
  }

  return {
    sessionId: session.id,
    window,
    windowId: await windowID(window),
    composer,
    ...browserTools(connection),
    delegate: async (workerName, title) => {
      let task = 1;
      // A test before this one can have finished the same tasks.
      await Promise.all(tasks.map(entry => rm(finishFile(workerName, entry), { force: true })));
      const delegation = toolOutput<{ subagent_id: string; child_session_id: string }>(
        await connection.client.callTool(
          {
            name: "compozy__subagent_delegate",
            arguments: {
              task: taskText(task),
              title,
              target: { agent: workerName },
              idempotency_key: workerName,
            },
          },
          undefined,
          callOptions
        )
      );
      const { subagent_id: subagentId, child_session_id: sessionId } = delegation;
      const childConnection = await hostedTools(runtime, workerName);
      connections.push(childConnection);
      return {
        subagentId,
        sessionId,
        name: title,
        ...browserTools(childConnection),
        finish: async () => {
          await writeFile(finishFile(workerName, task), "");
          await expect
            .poll(async () => rowOf(subagentId))
            .toMatchObject({ status: "completed", child_activity: "idle" });
        },
        startTask: async () => {
          task += 1;
          if (!tasks.includes(task)) throw new Error(`${title} has no turn for task ${task}.`);
          const response = await fetch(
            runtime.url(`/api/workspaces/${workspaceId}/sessions/${sessionId}/prompt`),
            {
              headers: { "content-type": "application/json" },
              method: "POST",
              body: JSON.stringify({
                idempotency_key: randomUUID(),
                message: taskText(task),
                message_id: randomUUID(),
              }),
            }
          );
          if (!response.ok) {
            throw new Error(`prompt failed with ${response.status}: ${await response.text()}`);
          }
          // The answer is an event stream that ends with the turn or with the daemon.
          void response.text().catch(() => undefined);
          await expect
            .poll(async () => rowOf(subagentId))
            .toMatchObject({ child_activity: "working" });
        },
      };
    },
    close: async () => {
      await Promise.all(connections.map(entry => teardownHostedMcp(entry, undefined)));
    },
  };
}
