import { readFile } from "node:fs/promises";
import { randomUUID } from "node:crypto";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { appWindow, closeAppWindow, sessionWindow } from "../fixtures/os-navigation";
import { type BrowserRuntime, waitForSeedSessionActive } from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

/**
 * E2E-009 (ADR-005, `_uiux.md` S9–S10): a parent that delegated ten subagents
 * keeps one sidebar row with a folded subagent branch, its inspector lists the roster, opening a
 * subagent reveals only that row under the parent, and plain spawned children
 * keep their nesting. Runtime truth comes from acpmock agents: the parent turn
 * calls `compozy__subagent_delegate` ten times through its hosted MCP server
 * (`native_tool_call`, like a real agent), and each child works for 30 s and
 * then completes. Every active child stays visible past the branch cap; once
 * they settle, a cold branch pages the same roster eight rows at a time.
 */

const fixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_subagents_navigation_fixture.json"
);
const parentAgent = "subagent-nav-parent";
const childAgent = "subagent-nav-child";

interface SessionPayload {
  id: string;
  workspace_id: string;
}

interface SubagentRow {
  subagent_id: string;
  child_session_id: string | null;
  title: string;
  status: string;
}

test.use({
  runtimeOptions: {
    modelsDevEnabled: false,
    seed: {
      mockAgents: [
        { fixturePath, fixtureAgent: parentAgent },
        { fixturePath, fixtureAgent: childAgent, runtimeProvider: "claude" },
      ],
    },
  },
});

// The branded provider is still the isolated ACP driver, never a live provider process.
async function configureWorkerProvider(runtime: BrowserRuntime) {
  if (!runtime.paths) throw new Error("Subagent metadata walk requires an isolated runtime");
  const definition = await readFile(
    path.join(runtime.paths.homeDir, "agents", childAgent, "AGENT.md"),
    "utf8"
  );
  const command = definition.match(/^command:\s+(.+)$/m)?.[1];
  if (!command) throw new Error("Seeded agent command is missing");
  await runtime.requestJSON("/api/settings/providers/claude", {
    method: "PUT",
    body: JSON.stringify({
      settings: {
        command,
        display_name: "Claude",
        harness: "acp",
        // The brand is Claude; the downstream protocol runtime is the isolated mock.
        runtime_provider: "acpmock",
        auth_mode: "none",
        models: {
          default: "claude-sonnet-5",
          reasoning: { apply: "acp_option" },
          curated: [
            {
              id: "claude-sonnet-5",
              display_name: "Sonnet 5",
              supports_reasoning: true,
              reasoning_efforts: ["medium"],
              default_reasoning_effort: "medium",
            },
          ],
        },
      },
    }),
  });
  // Provider overlays require a restart of this isolated fixture daemon.
  const restart = await runtime.requestJSON<{ operation_id: string }>(
    "/api/settings/actions/restart",
    {
      method: "POST",
      body: JSON.stringify({}),
    }
  );
  await expect
    .poll(
      async () => {
        try {
          return (
            await runtime.requestJSON<{ status: string }>(
              `/api/settings/actions/restart/${restart.operation_id}`
            )
          ).status;
        } catch {
          return "unavailable";
        }
      },
      { timeout: 120_000 }
    )
    .toBe("ready");
}

function sessionAPIPath(workspaceID: string, sessionID: string, suffix = ""): string {
  return `/api/workspaces/${encodeURIComponent(workspaceID)}/sessions/${encodeURIComponent(
    sessionID
  )}${suffix}`;
}

async function navigationWorkspace(runtime: BrowserRuntime) {
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("Subagent navigation walk requires a seeded workspace");
  return workspace;
}

async function createSession(
  runtime: BrowserRuntime,
  workspaceID: string,
  agentName: string,
  parentSessionID?: string,
  name?: string
): Promise<SessionPayload> {
  const { session } = await runtime.requestJSON<{ session: SessionPayload }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({
      agent_name: agentName,
      workspace: workspaceID,
      name,
      ...(parentSessionID ? { parent_session_id: parentSessionID } : {}),
    }),
  });
  await waitForSeedSessionActive(runtime, session.id);
  return session;
}

async function promptSession(
  runtime: BrowserRuntime,
  session: SessionPayload,
  message: string
): Promise<void> {
  const response = await fetch(
    runtime.url(sessionAPIPath(session.workspace_id, session.id, "/prompt")),
    {
      headers: { "content-type": "application/json" },
      method: "POST",
      body: JSON.stringify({ idempotency_key: randomUUID(), message, message_id: randomUUID() }),
    }
  );
  if (!response.ok) {
    throw new Error(`prompt failed with ${response.status}: ${await response.text()}`);
  }
  await response.text();
}

async function listSubagents(runtime: BrowserRuntime, parent: SessionPayload) {
  const { subagents } = await runtime.requestJSON<{ subagents: SubagentRow[] }>(
    `${sessionAPIPath(parent.workspace_id, parent.id, "/subagents")}?limit=200`
  );
  return subagents;
}

// E2E-009 owns the sidebar's child disclosure across real catalog refreshes and selection changes.
test("E2E-009: selected children survive a live rename until Show less or a thread fold", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1600, height: 1000 });
  await ensureProjectWorkspace(appPage, runtime);
  const workspace = await navigationWorkspace(runtime);
  const parent = await createSession(runtime, workspace.id, parentAgent);
  const children: SessionPayload[] = [];
  for (let index = 1; index <= 8; index++) {
    children.push(
      await createSession(runtime, workspace.id, parentAgent, parent.id, `Child 0${index}`)
    );
  }
  await appPage.goto(runtime.url(`/agents/${parentAgent}/sessions/${children[7]!.id}`), {
    waitUntil: "domcontentloaded",
  });
  const sidebar = appWindow(appPage, "session").getByTestId("session-sidebar");
  const thread = sidebar.getByTestId(`session-sidebar-thread-${parent.id}`);
  const row = (session: SessionPayload) =>
    thread.getByTestId(`session-sidebar-session-${session.id}`);
  const first = row(children[0]!);
  const seventh = row(children[6]!);
  const eighth = row(children[7]!);
  const more = thread.getByTestId(`session-sidebar-children-more-${parent.id}`);
  const done = sidebar.getByTestId("session-sidebar-selection-done");
  const renameParent = async (name: string) => {
    await runtime.requestJSON(sessionAPIPath(workspace.id, parent.id), {
      method: "PATCH",
      body: JSON.stringify({ name }),
    });
    await expect(row(parent)).toContainText(name);
  };
  const selectAll = async () => {
    await first.click({ modifiers: ["ControlOrMeta"] });
    await sidebar.getByRole("checkbox", { name: "Select all" }).click();
    await expect(seventh).toHaveAttribute("aria-pressed", "true");
    await expect(eighth).toHaveAttribute("aria-pressed", "true");
  };
  const expectRevealed = async () => {
    await expect(done).toHaveCount(0);
    await expect(seventh).toBeVisible();
    await expect(eighth).toBeVisible();
    await expect(more).toHaveText("Show less");
  };
  const expectSixChildren = async () => {
    await expect(more).toHaveText("Show 2 more");
    await expect(
      thread.getByTestId(/^session-sidebar-session-/).filter({ hasText: "Child 0" })
    ).toHaveCount(6);
    await expect(seventh).toHaveCount(0);
    await expect(eighth).toHaveCount(0);
  };

  await sidebar.getByRole("button", { name: "View options" }).click();
  await appPage.getByRole("menuitemradio", { name: "Name", exact: true }).click();
  await appPage.keyboard.press("Escape");
  await expect(eighth).toHaveAttribute("aria-current", "true");
  await expect(more).toHaveText("Show 1 more");
  await expect(seventh).toHaveCount(0);
  await selectAll();
  await renameParent("Renamed thread");
  await expect(seventh).toHaveAttribute("aria-pressed", "true");
  await done.click();
  await expectRevealed();
  await more.click();
  await expect(more).toHaveText("Show 1 more");
  await expect(seventh).toHaveCount(0);
  await expect(eighth).toHaveAttribute("aria-current", "true");

  // Picking the parent mounts its own rail. Neither child is current there.
  await row(parent).click();
  await expect(row(parent)).toHaveAttribute("aria-current", "true");
  await selectAll();
  await done.click();
  await expectRevealed();
  await renameParent("Refreshed thread");
  await expectRevealed();
  await more.click();
  await expectSixChildren();
  await selectAll();
  await done.click();
  await expectRevealed();
  const toggle = thread.getByTestId(`session-sidebar-thread-toggle-${parent.id}`);
  await toggle.click();
  await expect(first).toHaveCount(0);
  await toggle.click();
  await expectSixChildren();
});

test("E2E-009: ten subagents stay one sidebar row with a bounded branch and an inspector roster", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  test.setTimeout(180_000);
  await appPage.setViewportSize({ width: 1600, height: 1000 });
  await ensureProjectWorkspace(appPage, runtime);
  await configureWorkerProvider(runtime);
  const workspace = await navigationWorkspace(runtime);

  const other = await createSession(runtime, workspace.id, childAgent);
  const plainChild = await createSession(runtime, workspace.id, childAgent, other.id);
  const parent = await createSession(runtime, workspace.id, parentAgent);
  await promptSession(runtime, parent, "delegate ten subagents");

  const subagents = await listSubagents(runtime, parent);
  expect(subagents).toHaveLength(10);
  const childSessionIDs = subagents.map(row => row.child_session_id).filter(id => id !== null);
  expect(childSessionIDs).toHaveLength(10);

  await appPage.goto(runtime.url(`/agents/${parentAgent}/sessions/${parent.id}`), {
    waitUntil: "domcontentloaded",
  });
  const parentWin = sessionWindow(appPage, parent.id);
  const sidebar = parentWin.getByTestId("session-sidebar");
  await expect(sidebar).toBeVisible();

  await test.step("one parent row carries a folded 10/10 indicator and no subagent rows", async () => {
    const parentRow = sidebar.getByTestId(`session-sidebar-session-${parent.id}`);
    await expect(parentRow).toBeVisible();
    // The parent turn ended while its subagents work: the daemon badges it waiting on
    // sessions, not done (Sessions Kanban Business Rule 10, ADR-003).
    await expect(
      parentRow.locator('[data-badge="waiting"][data-waiting-on="sessions"]')
    ).toBeVisible();
    const indicator = sidebar.getByRole("button", { name: "10 of 10 subagents running" });
    await expect(indicator).toHaveText("10/10");
    await expect(indicator).toHaveAttribute("aria-expanded", "false");
    for (const id of childSessionIDs) {
      await expect(sidebar.getByTestId(`session-sidebar-session-${id}`)).toHaveCount(0);
    }
    // Plain spawned children keep their nesting.
    await expect(
      sidebar
        .getByTestId(`session-sidebar-thread-${other.id}`)
        .getByTestId(`session-sidebar-session-${plainChild.id}`)
    ).toBeVisible();
    await browserArtifacts.captureScreenshot("subagents-sidebar-indicator", appPage);
  });

  await test.step("unfolding the branch shows all ten active subagents without Show more", async () => {
    await sidebar.getByRole("button", { name: "10 of 10 subagents running" }).click();
    const branch = sidebar.getByTestId(`session-sidebar-subagents-${parent.id}`);
    // Invariant (#1732): every active row shows, even beyond the eight-row cap.
    // Owner: browser/daemon navigation; canonical suite: E2E-009.
    await expect(branch.getByRole("button", { name: /^Open Nav subagent/ })).toHaveCount(10);
    await expect(branch.getByRole("button", { name: /^Show \d+ more$/ })).toHaveCount(0);
    // The rows mount before their grid fold finishes opening. Clicking while
    // clipped makes scrollIntoView scroll the fold, then its settling geometry
    // can move the row between pointerdown and pointerup.
    await expect
      .poll(() =>
        branch.evaluate(element => {
          const fold = element.closest('[data-slot="session-list-branch"]');
          if (!fold) throw new Error("Subagent branch is missing its fold");
          return fold.getAnimations().filter(animation => animation.playState === "running").length;
        })
      )
      .toBe(0);
    for (const row of subagents) {
      await expect(
        branch.getByRole("button", { name: new RegExp(`^Open ${row.title} · `) })
      ).toBeVisible();
    }
    await browserArtifacts.captureScreenshot("subagents-sidebar-branch", appPage);
    // Invariant: a listed child opens its live drawer while preserving the parent.
    // Owner: browser/daemon navigation; canonical suite: E2E-009.
    const opened = branch
      .getByRole("button", { name: /^Open Nav subagent/, includeHidden: true })
      .first();
    const openLabel = await opened.getAttribute("aria-label");
    const target = subagents.find(row => openLabel?.startsWith(`Open ${row.title} · `));
    expect(target?.child_session_id).toBeTruthy();
    const title = target!.title;
    await opened.click();
    await expect(opened).toHaveAttribute("aria-current", "true");
    const drawer = appPage.locator('[data-slot="resizable-drawer"]');
    await expect(drawer).toBeVisible();
    await expect(drawer).toBeInViewport({ ratio: 1 });
    await expect(drawer).toHaveCSS("opacity", "1");
    await expect(drawer).toContainText(title);
    await expect(parentWin).toBeVisible();
    await browserArtifacts.captureScreenshot("subagents-sidebar-open-drawer", appPage);
    const otherRow = branch
      .getByRole("button", { name: /^Open Nav subagent/, includeHidden: true })
      .nth(1);
    const otherLabel = await otherRow.getAttribute("aria-label");
    const otherTarget = subagents.find(row => otherLabel?.startsWith(`Open ${row.title} · `));
    expect(otherTarget?.child_session_id).toBeTruthy();
    const otherTitle = otherTarget!.title;
    await otherRow.click();
    await expect(otherRow).toHaveAttribute("aria-current", "true");
    await expect(opened).not.toHaveAttribute("aria-current", "true");
    await expect(drawer).toHaveCount(1);
    await expect(drawer.getByRole("heading")).toContainText(otherTitle);
    await appPage.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
    await appPage.getByRole("button", { name: "Switch to light mode" }).click();
    await expect
      .poll(() =>
        opened.evaluate(
          element =>
            element.getAnimations().filter(animation => animation.playState === "running").length
        )
      )
      .toBe(0);
    await opened.click();
    await expect(drawer).toBeInViewport({ ratio: 1 });
    await browserArtifacts.captureScreenshot("subagents-sidebar-open-drawer-light", appPage);
    await appPage.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
    await appPage.getByRole("button", { name: "Switch to dark mode" }).click();
  });

  const roster = parentWin.getByTestId("session-inspector-subagents");

  await test.step("the inspector roster lists 6 rows, then Show 4 more", async () => {
    const inspectorToggle = parentWin.getByTestId("composer-context-button");
    if ((await inspectorToggle.getAttribute("aria-pressed")) !== "true")
      await inspectorToggle.click();
    await expect(roster).toBeVisible();
    await expect(roster.getByText("Subagents · 10 running")).toBeVisible();
    await expect(roster.getByRole("button", { name: /^Open Nav subagent/ })).toHaveCount(6);
    await expect(roster.getByRole("button", { name: "Show 4 more" })).toBeVisible();
    await browserArtifacts.captureScreenshot("subagents-inspector-roster", appPage);
  });

  await test.step("the inspector opens the drawer beside the unchanged parent", async () => {
    const opened = roster
      .getByRole("button", { name: /^Open Nav subagent/, includeHidden: true })
      .first();
    await opened.click();
    await expect(opened).toHaveAttribute("aria-current", "true");
    const drawer = appPage.locator('[data-slot="resizable-drawer"]');
    await expect(drawer).toBeVisible();
    await expect(drawer).toBeInViewport({ ratio: 1 });
    await expect(drawer).toHaveCSS("opacity", "1");
    await expect(parentWin).toBeVisible();
    await browserArtifacts.captureScreenshot("subagents-inspector-drawer", appPage);
    await appPage.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
    await appPage.getByRole("button", { name: "Switch to light mode" }).click();
    await expect
      .poll(() =>
        opened.evaluate(
          element =>
            element.getAnimations().filter(animation => animation.playState === "running").length
        )
      )
      .toBe(0);
    await opened.click();
    await expect(drawer).toBeInViewport({ ratio: 1 });
    await browserArtifacts.captureScreenshot("subagents-inspector-drawer-light", appPage);
    await drawer.getByRole("button", { name: "Open as session" }).click();
    const target = subagents[0]!;
    const childWin = sessionWindow(appPage, target.child_session_id!);
    await expect(childWin).toBeVisible();
    await childWin.getByTestId(`session-sidebar-session-${parent.id}`).click();
    await expect(parentWin).toBeVisible();
  });

  await test.step("the indicator settles live to a quiet total once every subagent completed", async () => {
    // No reload: the parent's catalog upserts carry the fresh summary to the open sidebar.
    const liveSidebar = parentWin.getByTestId("session-sidebar");
    const parentRow = liveSidebar.getByTestId(`session-sidebar-session-${parent.id}`);
    await expect(parentRow).toBeVisible();
    await expect(liveSidebar.getByRole("button", { name: "10 subagents" })).toHaveText("10", {
      timeout: 90_000,
    });
    expect((await listSubagents(runtime, parent)).map(row => row.status)).toEqual(
      Array.from({ length: 10 }, () => "completed")
    );
    await browserArtifacts.captureScreenshot("subagents-indicator-settled-live", appPage);
  });

  await test.step("the settled branch shows eight rows and pages its last two with a cursor", async () => {
    // Paging belongs to settled rows now: active work must never require Show more.
    // Close the parent's window before opening a fresh page on another session,
    // so no parent stream feeds the branch instead of the real paged list route.
    await closeAppWindow(appPage, parentWin);
    await expect(parentWin).toHaveCount(0);
    await appPage.goto(runtime.url(`/agents/${childAgent}/sessions/${other.id}`), {
      waitUntil: "domcontentloaded",
    });
    const coldSidebar = sessionWindow(appPage, other.id).getByTestId("session-sidebar");
    const indicator = coldSidebar.getByRole("button", { name: "10 subagents", exact: true });
    await expect(indicator).toBeVisible();
    if ((await indicator.getAttribute("aria-expanded")) !== "true") await indicator.click();
    const branch = coldSidebar.getByTestId(`session-sidebar-subagents-${parent.id}`);
    await expect(branch.getByRole("button", { name: /^Open Nav subagent/ })).toHaveCount(8);
    const more = branch.getByRole("button", { name: "Show 2 more", exact: true });
    await expect(more).toBeVisible();
    await expect
      .poll(() =>
        branch.evaluate(element => {
          const fold = element.closest('[data-slot="session-list-branch"]');
          if (!fold) throw new Error("Subagent branch is missing its fold");
          return fold.getAnimations().filter(animation => animation.playState === "running").length;
        })
      )
      .toBe(0);
    const nextPage = appPage.waitForResponse(response => {
      const url = new URL(response.url());
      return (
        url.pathname === sessionAPIPath(parent.workspace_id, parent.id, "/subagents") &&
        url.searchParams.get("order") === "urgency" &&
        Boolean(url.searchParams.get("cursor"))
      );
    });
    await more.click();
    expect((await nextPage).ok()).toBe(true);
    await expect(branch.getByRole("button", { name: /^Open Nav subagent/ })).toHaveCount(10);
    for (const row of subagents) {
      await expect(
        branch.getByRole("button", { name: new RegExp(`^Open ${row.title} · `) })
      ).toBeVisible();
    }
    await expect(more).toHaveCount(0);
    await browserArtifacts.captureScreenshot("subagents-sidebar-settled-paged", appPage);
  });

  // Invariant: removal through another public client closes the selected drawer without navigation.
  // Owner: real browser/daemon roster convergence; canonical suite: subagent navigation E2E-009.
  await test.step("deleting the inspected subagent through HTTP closes its drawer live", async () => {
    await appPage.goto(runtime.url(`/agents/${parentAgent}/sessions/${parent.id}`), {
      waitUntil: "domcontentloaded",
    });
    const liveSidebar = sessionWindow(appPage, parent.id).getByTestId("session-sidebar");
    const indicator = liveSidebar.getByRole("button", { name: "10 subagents", exact: true });
    await expect(indicator).toBeVisible();
    if ((await indicator.getAttribute("aria-expanded")) !== "true") await indicator.click();
    const branch = liveSidebar.getByTestId(`session-sidebar-subagents-${parent.id}`);
    const selected = branch.getByRole("button", {
      name: new RegExp(`^Open ${subagents[0]!.title} · `),
    });
    await selected.click();
    const drawer = appPage.locator('[data-slot="resizable-drawer"]');
    await expect(drawer).toBeVisible();
    const response = await fetch(
      runtime.url(
        `/api/workspaces/${encodeURIComponent(parent.workspace_id)}/subagents/${encodeURIComponent(subagents[0]!.subagent_id)}`
      ),
      { method: "DELETE" }
    );
    expect(response.ok).toBe(true);
    await expect(drawer).toHaveCount(0);
    await expect(
      liveSidebar.getByRole("button", { name: "9 subagents", exact: true })
    ).toBeVisible();
    await browserArtifacts.captureScreenshot("subagents-remote-removal-closes-drawer", appPage);
  });

  // E2E-009 owns the pin control, rendered thread, and roster after an Active page refresh.
  await test.step("unpin keeps the child rows and roster under a parent outside the Active page", async () => {
    const firstChild = await createSession(runtime, workspace.id, childAgent, parent.id);
    const secondChild = await createSession(runtime, workspace.id, childAgent, parent.id);
    const liveSidebar = sessionWindow(appPage, parent.id).getByTestId("session-sidebar");
    await liveSidebar.getByTestId(`session-sidebar-session-${parent.id}`).hover();
    const pin = liveSidebar.getByTestId(`session-row-pin-${parent.id}`);
    await pin.click();
    const pinned = liveSidebar.getByTestId("session-sidebar-pinned");
    await pinned.getByTestId(`session-sidebar-session-${parent.id}`).hover();
    const unpin = pinned.getByTestId(`session-row-pin-${parent.id}`);
    await expect(unpin).toHaveAccessibleName(/^Unpin:/);
    const pinnedThread = pinned.getByTestId(`session-sidebar-thread-${parent.id}`);
    const pinnedChildren = pinnedThread.getByRole("button", {
      name: "2 child sessions",
      exact: true,
    });
    await expect(pinnedChildren).toBeVisible();
    if ((await pinnedChildren.getAttribute("aria-expanded")) !== "true") {
      await pinnedChildren.click();
    }
    await expect(
      pinnedThread.getByTestId(`session-sidebar-session-${secondChild.id}`)
    ).toBeVisible();
    await browserArtifacts.captureScreenshot("session-paged-thread-pinned", appPage);

    // Use a smaller real catalog page so both children rank ahead of their parent.
    await appPage.route(
      url => url.pathname === "/api/sessions" && url.searchParams.get("pinned") === "exclude",
      async route => {
        const url = new URL(route.request().url());
        url.searchParams.set("limit", "2");
        url.searchParams.set("sort", "created");
        await route.continue({ url: url.toString() });
      }
    );
    const activePage = appPage.waitForResponse(async response => {
      const url = new URL(response.url());
      if (url.pathname !== "/api/sessions" || url.searchParams.get("pinned") !== "exclude") {
        return false;
      }
      if (!response.ok()) return false;
      const { sessions } = (await response.json()) as { sessions: SessionPayload[] };
      return (
        sessions.length === 2 &&
        sessions[0]?.id === secondChild.id &&
        sessions[1]?.id === firstChild.id
      );
    });
    await pinned.getByTestId(`session-sidebar-session-${parent.id}`).hover();
    await unpin.click();
    await activePage;
    await expect(pinned).toHaveCount(0);

    const thread = liveSidebar.getByTestId(`session-sidebar-thread-${parent.id}`);
    const children = thread.getByRole("button", { name: "2 child sessions", exact: true });
    await expect(children).toBeVisible();
    if ((await children.getAttribute("aria-expanded")) !== "true") await children.click();
    for (const child of [firstChild, secondChild]) {
      const row = liveSidebar.getByTestId(`session-sidebar-session-${child.id}`);
      await expect(row).toHaveCount(1);
      await expect(thread.getByTestId(`session-sidebar-session-${child.id}`)).toBeVisible();
    }
    await browserArtifacts.captureScreenshot("session-paged-thread-unpinned", appPage);
    const subagentsToggle = thread.getByRole("button", { name: "9 subagents", exact: true });
    await subagentsToggle.click();
    const branch = thread.getByTestId(`session-sidebar-subagents-${parent.id}`);
    await expect(branch.getByRole("button", { name: /^Open Nav subagent/ }).first()).toBeVisible();
    await browserArtifacts.captureScreenshot("session-paged-thread-roster", appPage);
  });

  // E2E-005: apply label filter + label grouping, pin the mother, unpin at the Active cut,
  // reveal children past the branch cap (6), open the subagent roster, Load more, and verify
  // one instance of each eligible member under the correct path with no child label editor.
  await test.step("E2E-005: label filter + label grouping preserves Pinned block, unpins at Active cut, expands past branch cap and roster, and keeps child non-editable", async () => {
    // Clear the earlier E2E-009 limit=2 route before configuring our exact Active-cut route.
    await appPage.unroute(
      url => url.pathname === "/api/sessions" && url.searchParams.get("pinned") === "exclude"
    );

    const cat0 = await runtime.requestJSON<{ revision: string }>(
      "/api/session-labels?profile=default"
    );
    const grp = await runtime.requestJSON<{ revision: string; group: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_group",
          expected_revision: cat0.revision,
          name: "Priority",
          mode: "single",
        }),
      }
    );
    const high = await runtime.requestJSON<{ revision: string; label: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_label",
          expected_revision: grp.revision,
          name: "High",
          color: "#F97316",
          group_id: grp.group.id,
        }),
      }
    );

    // Add 5 more direct children under parent (2 from E2E-009 + 5 = 7 > CHILD_BRANCH_LIMIT 6)
    // and one newer High-labeled root so parent sits past a limit=1 Active page cut.
    const extraChildren: SessionPayload[] = [];
    for (let i = 3; i <= 7; i += 1) {
      extraChildren.push(await createSession(runtime, workspace.id, childAgent, parent.id));
    }
    const newerHighRoot = await createSession(runtime, workspace.id, childAgent);

    for (const rootId of [parent.id, newerHighRoot.id]) {
      const cur = await runtime.requestJSON<{ revision: string }>(
        `/api/workspaces/${workspace.id}/sessions/${rootId}/labels?profile=default`
      );
      await runtime.requestJSON(
        `/api/workspaces/${workspace.id}/sessions/${rootId}/labels?profile=default`,
        {
          method: "PATCH",
          body: JSON.stringify({
            expected_revision: cur.revision,
            catalog_revision: high.revision,
            add: [high.label.id],
          }),
        }
      );
    }

    const liveSidebar = sessionWindow(appPage, parent.id).getByTestId("session-sidebar");
    // Apply Filter → Labels → High (excludes unlabeled `other`).
    await liveSidebar.getByTestId("session-sidebar-filter-trigger").click();
    await appPage.getByRole("option", { name: "Labels", exact: true }).click();
    await appPage
      .getByTestId("session-label-filter-panel")
      .getByRole("checkbox", { name: /^High\b/ })
      .click();
    await appPage.keyboard.press("Escape");
    await appPage.keyboard.press("Escape");
    await expect(liveSidebar.getByTestId("session-sidebar-filter-chips")).toContainText("High");
    await expect(liveSidebar.getByTestId(`session-sidebar-session-${other.id}`)).toHaveCount(0);

    // Group by → Priority.
    await liveSidebar.getByTestId("session-sidebar-view-options-trigger").click();
    await appPage.getByTestId("session-sidebar-group-by-label-priority").click();
    await appPage.keyboard.press("Escape");
    const highSection = liveSidebar.getByTestId(`session-sidebar-label-section-${high.label.id}`);
    await expect(highSection).toBeVisible();

    // Pin the mother (`parent`), verify Pinned section stays above label sections with one instance.
    await liveSidebar.getByTestId(`session-sidebar-session-${parent.id}`).hover();
    await liveSidebar.getByTestId(`session-row-pin-${parent.id}`).click();
    const pinned = liveSidebar.getByTestId("session-sidebar-pinned");
    await expect(pinned.getByTestId(`session-sidebar-session-${parent.id}`)).toBeVisible();
    await expect(pinned.locator(`#session-label-marks-${parent.id}`)).toContainText("High");
    await expect(liveSidebar.getByTestId(`session-sidebar-session-${parent.id}`)).toHaveCount(1);
    await expect(
      highSection.getByTestId(`session-sidebar-session-${newerHighRoot.id}`)
    ).toBeVisible();
    await browserArtifacts.captureScreenshot("e2e-005-pinned-label-grouping", appPage);

    // Enforce a 1-thread real server page cut on the High label section before unpinning parent,
    // so newerHighRoot occupies page 1 and unpinned parent sits past the Active cut.
    const activeCutRoute = async (route: import("@playwright/test").Route) => {
      const url = new URL(route.request().url());
      if (
        url.pathname === "/api/sessions" &&
        url.searchParams.get("pinned") === "exclude" &&
        url.searchParams.get("label_bucket") === high.label.id
      ) {
        url.searchParams.set("limit", "1");
        url.searchParams.set("sort", "created");
        await route.continue({ url: url.toString() });
        return;
      }
      await route.fallback();
    };
    await appPage.route("**/api/sessions**", activeCutRoute);

    try {
      const page1AfterUnpin = appPage.waitForResponse(response => {
        const url = new URL(response.url());
        return (
          url.pathname === "/api/sessions" &&
          url.searchParams.get("pinned") === "exclude" &&
          url.searchParams.get("label_bucket") === high.label.id &&
          !url.searchParams.has("cursor") &&
          response.ok()
        );
      });
      await pinned.getByTestId(`session-sidebar-session-${parent.id}`).hover();
      await pinned.getByTestId(`session-row-pin-${parent.id}`).click();
      await page1AfterUnpin;
      await expect(pinned).toHaveCount(0);

      // Page 1 shows newerHighRoot; click Load more to pull unpinned parent past the Active cut.
      await expect(
        highSection.getByTestId(`session-sidebar-session-${newerHighRoot.id}`)
      ).toBeVisible();
      const loadMore = highSection.getByRole("button", { name: "Load more" });
      await expect(loadMore).toBeVisible();
      const nextPageRes = appPage.waitForResponse(response => {
        const url = new URL(response.url());
        return (
          url.pathname === "/api/sessions" &&
          url.searchParams.get("label_bucket") === high.label.id &&
          Boolean(url.searchParams.get("cursor")) &&
          response.ok()
        );
      });
      await loadMore.click();
      await nextPageRes;

      // Verify exactly one instance of each matching root in High, no duplicates.
      await expect(
        highSection.getByTestId(`session-sidebar-session-${newerHighRoot.id}`)
      ).toHaveCount(1);
      await expect(highSection.getByTestId(`session-sidebar-session-${parent.id}`)).toHaveCount(1);
      await expect(liveSidebar.getByTestId(`session-sidebar-session-${parent.id}`)).toHaveCount(1);
      await expect(loadMore).toHaveCount(0);

      // Reveal children past the branch cap (7 direct children > CHILD_BRANCH_LIMIT 6).
      const parentThread = highSection.getByTestId(`session-sidebar-thread-${parent.id}`);
      const childrenToggle = parentThread.getByRole("button", {
        name: "7 child sessions",
        exact: true,
      });
      await expect(childrenToggle).toBeVisible();
      if ((await childrenToggle.getAttribute("aria-expanded")) !== "true") {
        await childrenToggle.click();
      }
      const showMoreChildren = parentThread.getByTestId(
        `session-sidebar-children-more-${parent.id}`
      );
      await expect(showMoreChildren).toBeVisible();
      await expect(showMoreChildren).toHaveText("Show 1 more");
      await showMoreChildren.click();
      await expect(showMoreChildren).toHaveText("Show less");

      for (const child of extraChildren) {
        await expect(parentThread.getByTestId(`session-sidebar-session-${child.id}`)).toBeVisible();
        await expect(liveSidebar.getByTestId(`session-sidebar-session-${child.id}`)).toHaveCount(1);
      }

      // Verify child row has no independent label marks and no Labels editor in overflow menu.
      const sampleChild = extraChildren[0]!;
      await expect(liveSidebar.locator(`#session-label-marks-${sampleChild.id}`)).toHaveCount(0);
      await parentThread.getByTestId(`session-sidebar-session-${sampleChild.id}`).hover();
      await parentThread.getByTestId(`session-row-actions-${sampleChild.id}`).click();
      const childMenuRename = appPage.getByRole("menuitem", { name: "Rename session" });
      await expect(childMenuRename).toBeVisible();
      await expect(appPage.getByRole("menuitem", { name: /^Labels/i })).toHaveCount(0);
      await appPage.keyboard.press("Escape");
      await expect(childMenuRename).toHaveCount(0);

      // Open the subagent roster under the labeled, grouped, unpinned mother.
      const subagentsToggle = parentThread.getByRole("button", {
        name: "9 subagents",
        exact: true,
      });
      await subagentsToggle.click();
      const subagentBranch = parentThread.getByTestId(`session-sidebar-subagents-${parent.id}`);
      await expect(
        subagentBranch.getByRole("button", { name: /^Open Nav subagent/ }).first()
      ).toBeVisible();
      await browserArtifacts.captureScreenshot("e2e-005-unpinned-branch-cap-roster", appPage);
    } finally {
      await appPage.unroute("**/api/sessions**", activeCutRoute);
    }
  });
});
