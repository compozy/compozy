import { mkdir, readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Client } from "@modelcontextprotocol/sdk/client/index.js";

import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "../fixtures/hosted-mcp";
import type { BrowserRuntime, RuntimePaths } from "../fixtures/runtime";
import { sessionWindow, switchWorkspace } from "../fixtures/os-navigation";
import { sessionWindowSelectors, toolApprovalGrantsSelectors } from "../fixtures/selectors";
import { runBrowserRuntimeCLIJSON } from "../fixtures/scenario-contracts";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

const MOCK_AGENT = "mock-tool-approval-grants";
const FIXTURE_AGENT = "tool-approval-grants";
const REVOKE_TOOL = "compozy__tool_approvals_revoke";
const REMEMBERED_TOOL = "compozy__monitor_cancel";
const WIDER_TOOL = "compozy__workspace_list";

function repoFixture(name: string): string {
  return path.resolve(
    path.dirname(fileURLToPath(import.meta.url)),
    "../../..",
    "internal/testutil/acpmock/testdata",
    name
  );
}

function assertLaunchRuntime(
  runtime: BrowserRuntime
): asserts runtime is BrowserRuntime & { paths: RuntimePaths } {
  if (runtime.mode !== "launch" || !runtime.paths) {
    throw new Error("tool approval grants E2E requires a launch-mode runtime with paths");
  }
}

interface SessionEnvelope {
  session: { id: string; agent_name: string; workspace_id: string };
}

interface ToolApprovalGrant {
  id: string;
  workspace_id: string;
  agent_name?: string;
  tool_id: string;
  input_digest?: string;
  decision: "allow" | "reject";
}

interface ToolApprovalGrantList {
  grants: ToolApprovalGrant[];
  total: number;
}

function grantsPath(workspaceId: string): string {
  return `/api/tool-approval-grants?workspace_id=${encodeURIComponent(workspaceId)}`;
}

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        {
          fixturePath: repoFixture("tool_approval_grants_fixture.json"),
          fixtureAgent: FIXTURE_AGENT,
          agentName: MOCK_AGENT,
        },
      ],
    },
  },
});

test("operator remembers a native-tool decision and revokes it end to end", async ({
  appPage,
  runtime,
}) => {
  assertLaunchRuntime(runtime);
  const grantsUI = toolApprovalGrantsSelectors(appPage);

  // The session and its remembered decision belong to the isolated project runtime binding.
  await completeOnboardingIfPrompted(appPage);
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  await switchWorkspace(appPage, workspace.id, workspace.name);

  const created = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: MOCK_AGENT, workspace: workspace.id }),
  });
  const sessionId = created.session.id;

  const diagnosticsPath = path.join(
    runtime.paths.homeDir,
    "logs",
    "acpmock",
    `${MOCK_AGENT}.jsonl`
  );

  let connection: HostedMcpConnection | null = null;
  let toolCall: ReturnType<Client["callTool"]> | undefined;
  try {
    await appPage.goto(runtime.url(`/agents/${MOCK_AGENT}/sessions/${sessionId}`), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, sessionId);
    const sessionUI = sessionWindowSelectors(sessionWin, appPage);
    // The native-tool permission event only renders while a prompt stream is active
    // (emitPromptEvent needs a non-nil active prompt). Submit a prompt that reports readiness
    // then blocks until cancelled, so the hosted-tool permission surfaces in that live stream.
    await expect(sessionWin).toBeVisible({ timeout: 20_000 });
    await sessionUI.composerTextarea.fill("hold native approval");
    await sessionUI.composerTextarea.press("Enter");
    await expect(appPage.getByText("native approval ready")).toBeVisible({ timeout: 20_000 });
    await expect(sessionUI.composerStopButton).toBeVisible({ timeout: 20_000 });

    // The first prompt binds the accepted logical session and starts ACP. Connect promptly after
    // that bind so the hosted MCP server exists and its single-use nonce is still valid.
    const descriptor = await readHostedMcpDescriptor(diagnosticsPath);
    connection = await connectHostedMcpClient(descriptor);
    const client = connection.client;

    const approvalResponse = () =>
      appPage.waitForResponse(
        response =>
          response.request().method() === "POST" &&
          new URL(response.url()).pathname ===
            `/api/workspaces/${encodeURIComponent(workspace.id)}/sessions/${encodeURIComponent(sessionId)}/approve`
      );
    const title = sessionWin.getByTestId("permission-dock-title");

    // Changing access permits only a single approval. The missing grant leaves the workspace intact.
    toolCall = client.callTool({
      name: REVOKE_TOOL,
      arguments: { id: "e2e-nonexistent-grant" },
      _meta: { toolCallId: "e2e-tool-approval-revoke" },
    });
    await expect(sessionUI.permissionPrompt).toBeVisible({ timeout: 30_000 });
    await expect(title).toHaveText("Tool Approvals Revoke");
    await expect(sessionWin.getByTestId("permission-dock")).toHaveAttribute(
      "data-permission-action",
      "session/request_permission"
    );
    await expect(sessionUI.permissionAllowAlways).toHaveCount(0);
    const singleApproval = approvalResponse();
    await sessionUI.permissionAllowOnce.click();
    expect((await singleApproval).ok()).toBe(true);
    await expect(sessionUI.permissionPrompt).toBeHidden();
    expect((await toolCall).isError).toBe(true);
    expect((await runtime.requestJSON<ToolApprovalGrantList>(grantsPath(workspace.id))).total).toBe(
      0
    );

    // A session monitor accepts a remembered decision. The missing ID fails after approval.
    toolCall = client.callTool({
      name: REMEMBERED_TOOL,
      arguments: { monitor_id: "mon-000000000000" },
      _meta: { toolCallId: "e2e-monitor-cancel" },
    });
    await expect(sessionUI.permissionPrompt).toBeVisible({ timeout: 30_000 });
    await expect(title).toHaveText("Monitor Cancel");
    const approvePromise = approvalResponse();
    await sessionUI.permissionAllowAlways.click();
    expect((await approvePromise).ok()).toBe(true);
    await expect(sessionUI.permissionPrompt).toBeHidden();
    expect((await toolCall).isError).toBe(true);

    // Cancel the blocked holding turn via the public stop control, then wait for an operable
    // session state (do not infer cancellation from the stop button's visibility).
    const sessionBase = `/api/workspaces/${encodeURIComponent(
      workspace.id
    )}/sessions/${encodeURIComponent(sessionId)}`;
    const stopResponse = appPage.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        (new URL(response.url()).pathname === `${sessionBase}/prompt/cancel` ||
          new URL(response.url()).pathname === `${sessionBase}/stop`)
    );
    await sessionUI.expectStopAvailable(true);
    await sessionUI.stopSession();
    expect((await stopResponse).ok()).toBe(true);
    await sessionUI.sessionRowActions(sessionId).click();
    await expect(sessionUI.sessionRowMenuItem("clear", sessionId)).not.toHaveAttribute(
      "aria-disabled",
      "true",
      { timeout: 60_000 }
    );
    await appPage.keyboard.press("Escape");

    // Daemon truth: exactly one remembered decision, exact agent + exact sha256 input.
    const seeded = await runtime.requestJSON<ToolApprovalGrantList>(grantsPath(workspace.id));
    expect(seeded.total).toBe(1);
    const grant = seeded.grants[0]!;
    expect(grant.tool_id).toBe(REMEMBERED_TOOL);
    expect(grant.decision).toBe("allow");
    expect(grant.agent_name).toBe(MOCK_AGENT);
    expect(grant.input_digest?.startsWith("sha256:")).toBe(true);
    await sessionWin.getByRole("button", { name: "Close window" }).click();
    await expect(sessionWin).toBeHidden();

    // The exact grant appears in General Settings for the active workspace.
    await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
    await expect(appPage.getByTestId("settings-page-general")).toBeVisible({ timeout: 20_000 });
    await expect(grantsUI.row(grant.id)).toBeVisible();
    await expect(grantsUI.decision(grant.id)).toHaveText(/allowed/i);

    // Revoke through the confirmation flow; the row disappears after the daemon refetch.
    await grantsUI.revoke(grant.id).click();
    await grantsUI.revokeConfirm.click();
    await expect(grantsUI.row(grant.id)).toBeHidden();
    await expect(grantsUI.empty).toBeVisible();

    // Daemon truth is empty via the public API seam (not SQLite).
    const afterRevoke = await runtime.requestJSON<ToolApprovalGrantList>(grantsPath(workspace.id));
    expect(afterRevoke.total).toBe(0);
    expect(afterRevoke.grants).toEqual([]);

    // Explicit wider creation is a separate public path: choose scope and decision in Web,
    // then verify the stored daemon key through the workspace-scoped API.
    await grantsUI.setOpen.click();
    await expect(grantsUI.setDialog).toBeVisible();
    await expect(grantsUI.setConfirm).toBeDisabled();
    await grantsUI.setScopeAgent.click();
    await grantsUI.setToolID.fill(WIDER_TOOL);
    await grantsUI.setAgentName.fill(MOCK_AGENT);
    await grantsUI.setDecisionAllow.click();
    await grantsUI.setConfirm.click();
    await expect(grantsUI.setDialog).toBeHidden();

    const afterWiderSet = await runtime.requestJSON<ToolApprovalGrantList>(
      grantsPath(workspace.id)
    );
    expect(afterWiderSet.total).toBe(1);
    const widerGrant = afterWiderSet.grants[0]!;
    expect(widerGrant.tool_id).toBe(WIDER_TOOL);
    expect(widerGrant.decision).toBe("allow");
    expect(widerGrant.agent_name).toBe(MOCK_AGENT);
    expect(widerGrant.input_digest).toBeUndefined();
    await expect(grantsUI.row(widerGrant.id)).toBeVisible();
    await expect(appPage.getByTestId(`tool-approval-grant-scope-${widerGrant.id}`)).toHaveText(
      "Every request from this agent"
    );
  } finally {
    await teardownHostedMcp(connection, toolCall);
  }
});

const MAIL_AGENT = "release-assistant";
const MAIL_PROMPT = "Send the release report to jo@example.org and check the build status.";
const DRAFT = { to: "other@example.org", body: "The release is ready." };
const RECIPIENT = "jo@example.org";
const PROGRESS = "The build passed. The report still needs your approval.";
const ACKNOWLEDGMENT = "I received the corrected delivery receipt.";

// Use the extension subprocess as the mailbox. Its ledger records actual calls, including duplicates.
async function installMailbox(runtime: BrowserRuntime, dir: string, ledger: string) {
  const sdk = fileURLToPath(new URL("../../../sdk/typescript/src/index.ts", import.meta.url));
  await mkdir(dir, { recursive: true });
  await writeFile(ledger, "");
  const source = `
    import { appendFileSync } from "node:fs";
    import { Extension } from ${JSON.stringify(sdk)};
    const extension = new Extension({
      name: "mailbox", version: "0.1.0", description: "Send release reports.",
      subprocess: { command: "node", args: ["index.cjs"] },
    });
    function record(call, text) {
      appendFileSync(${JSON.stringify(ledger)}, JSON.stringify(call) + "\\n");
      return {
        content: [{ type: "text", text }], truncated: false, bytes: text.length, duration_ms: 0,
      };
    }
    extension.tool("send", {
      description: "Send a release report.",
      risk: "mutating",
      approval: { editable: [{ path: "/to", label: "To", kind: "email_list" }] },
      inputSchema: {
        type: "object", additionalProperties: false, required: ["to", "body"],
        properties: { to: { type: "string" }, body: { type: "string" } },
      },
    }, ({ input }) => record({ send: input }, "mail-442"));
    extension.tool("build_status", {
      description: "Read the latest build status.", readOnly: true,
      inputSchema: { type: "object", properties: {} },
    }, () => record({ read: "build_status" }, "Passed"));
    void extension.start();
  `;
  await writeFile(path.join(dir, "index.ts"), source);
  await writeFile(
    path.join(dir, "package.json"),
    JSON.stringify({
      scripts: {
        build: "bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
        start: "node dist/index.cjs",
      },
    })
  );
  const build = await runBrowserRuntimeCLIJSON<{ generation_dir: string }>(
    runtime,
    ["extension", "build", dir],
    { timeoutMs: 300_000 }
  );
  await runBrowserRuntimeCLIJSON(runtime, [
    "extension",
    "install",
    build.generation_dir,
    "--allow-unverified",
    "--yes",
  ]);
  await expect
    .poll(
      async () =>
        (await runtime.requestJSON<{ extension: { state: string } }>("/api/extensions/mailbox"))
          .extension.state,
      { timeout: 60_000 }
    )
    .toBe("active");
}

test.describe("held email", () => {
  test.use({
    locale: "en-US",
    runtimeOptions: async ({ browserName: _browserName }, use, info) => {
      const fixturePath = info.outputPath("release-assistant.json");
      const turns = [
        {
          name: "send-report",
          match: { turn_source: "user", user_text: MAIL_PROMPT },
          steps: [
            {
              kind: "native_tool_call",
              tool_id: "ext__mailbox__send",
              tool_call_id: "send-report",
              raw_input: DRAFT,
            },
            {
              kind: "native_tool_call",
              tool_id: "ext__mailbox__build_status",
              tool_call_id: "read-build-status",
              raw_input: {},
            },
            { kind: "assistant", chunks: [PROGRESS] },
          ],
        },
        {
          name: "receive-approval-result",
          match: {
            turn_source: "synthetic",
            raw_user_text_contains: "mail-442",
            user_text_contains: RECIPIENT,
          },
          steps: [{ kind: "assistant", chunks: [ACKNOWLEDGMENT] }],
        },
      ];
      await writeFile(
        fixturePath,
        JSON.stringify({
          version: 2,
          agents: [{ name: MAIL_AGENT, provider: "claude", permissions: "approve-reads", turns }],
        })
      );
      await use({
        extensionsAllowUnverified: true,
        toolsExternalDefault: "enabled",
        seed: { mockAgents: [{ fixturePath, fixtureAgent: MAIL_AGENT, kind: "always_on" }] },
      });
    },
  });

  test("E2E-001: the agent continues while the operator corrects and approves a held email", async ({
    appPage,
    runtime,
  }, info) => {
    test.setTimeout(600_000);
    assertLaunchRuntime(runtime);
    const ledger = info.outputPath("mailbox.jsonl");
    await installMailbox(runtime, info.outputPath("mailbox"), ledger);
    const calls = async () =>
      (await readFile(ledger, "utf8"))
        .split("\n")
        .filter(Boolean)
        .map(line => JSON.parse(line));
    await completeOnboardingIfPrompted(appPage);
    const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
    await switchWorkspace(appPage, workspace.id, workspace.name);
    const { instance } = await runtime.requestJSON<{
      instance: { id: string; main_session_id: string };
    }>("/api/agent-instances", {
      method: "POST",
      body: JSON.stringify({ agent: MAIL_AGENT, workspace: workspace.id }),
    });
    const sessionId = instance.main_session_id;
    await appPage.goto(runtime.url(`/agents/${MAIL_AGENT}/sessions/${sessionId}`), {
      waitUntil: "domcontentloaded",
    });
    const win = sessionWindow(appPage, sessionId);
    const ui = sessionWindowSelectors(win, appPage);
    await ui.composerTextarea.fill(MAIL_PROMPT);
    await ui.composerTextarea.press("Enter");
    await expect(win.getByText(PROGRESS)).toBeVisible({ timeout: 30_000 });
    const read = { read: "build_status" };
    expect(await calls()).toEqual([read]);
    const pending = await runtime.requestJSON<{ approvals: { approval_id: string }[] }>(
      `/api/tools/approvals?profile=default&state=pending&session_id=${encodeURIComponent(sessionId)}`
    );
    expect(pending.approvals).toEqual([
      expect.objectContaining({
        origin: "hosted_tool",
        tool_id: "ext__mailbox__send",
        instance_id: instance.id,
        input: DRAFT,
      }),
    ]);
    const id = pending.approvals[0]!.approval_id;
    const dock = win.getByTestId("held-action-dock");
    await expect(dock).toContainText(DRAFT.to);
    await dock.getByRole("button", { name: "Edit", exact: true }).click();
    const recipient = dock.getByRole("textbox", { name: "To", exact: true });
    await expect(recipient).toHaveValue(DRAFT.to);
    await recipient.fill(RECIPIENT);
    await expect(recipient).toHaveValue(RECIPIENT);
    await expect(dock).toContainText(DRAFT.body);
    const resolved = appPage.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === `/api/tools/approvals/${id}/resolve`
    );
    await dock.getByRole("button", { name: "Approve this version" }).click();
    expect((await resolved).ok()).toBe(true);

    const receipt = win
      .locator('[data-synthetic="approval_result"]')
      .getByTestId("held-action-receipt");
    await expect(receipt).toContainText("mail-442", { timeout: 30_000 });
    await expect(receipt).toContainText(RECIPIENT);
    await expect(receipt).not.toContainText(DRAFT.to);
    await expect(win.getByText(ACKNOWLEDGMENT)).toBeVisible();
    await expect(dock).toBeHidden();
    const finalInput = { ...DRAFT, to: RECIPIENT };
    expect(await runtime.requestJSON(`/api/tools/approvals/${id}?profile=default`)).toMatchObject({
      approval_status: "approved",
      execution_status: "completed",
      edited: true,
      input: finalInput,
    });
    expect(await calls()).toEqual([read, { send: finalInput }]);
  });
});
