import { randomUUID } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import type { Locator, Page } from "@playwright/test";

import { sessionWindow } from "./os-navigation";
import type { BrowserRuntime } from "./runtime";
import { sessionWindowSelectors } from "./selectors";
import { expect } from "./test";
import { completeOnboardingIfPrompted } from "./workspace";

export interface SessionMessageParty {
  sessionId: string;
  window: Locator;
}

export interface SessionMessageScene {
  page: Page;
  runtime: BrowserRuntime;
  workspaceId: string;
}

export interface TempFixtureHandle {
  path: string;
  writeReplacements: (replacements: Record<string, string>) => void;
}

/** Copies an acpmock template fixture into a worker-local temp file so tests can inject runtime IDs. */
export function createTempFixtureHandle(sourcePath: string, tempPrefix: string): TempFixtureHandle {
  const template = readFileSync(sourcePath, "utf8");
  const targetPath = path.join(
    mkdtempSync(path.join(os.tmpdir(), tempPrefix)),
    path.basename(sourcePath)
  );
  writeFileSync(targetPath, template, "utf8");
  return {
    path: targetPath,
    writeReplacements(replacements) {
      let next = template;
      for (const [placeholder, value] of Object.entries(replacements)) {
        next = next.replaceAll(placeholder, value);
      }
      writeFileSync(targetPath, next, "utf8");
    },
  };
}

export function sessionAPIPath(workspaceId: string, sessionId: string, suffix = ""): string {
  return `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(
    sessionId
  )}${suffix}`;
}

export async function prepareSessionMessageScene(
  appPage: Page,
  runtime: BrowserRuntime
): Promise<SessionMessageScene> {
  if (!runtime.paths) throw new Error("session message E2E requires an isolated runtime");
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  return { page: appPage, runtime, workspaceId: workspace.id };
}

export async function createNamedSession(
  scene: SessionMessageScene,
  agentName: string,
  name: string
): Promise<string> {
  const created = await scene.runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, name, workspace: scene.workspaceId }),
  });
  return created.session.id;
}

export async function openNamedSession(
  scene: SessionMessageScene,
  agentName: string,
  sessionId: string
): Promise<SessionMessageParty> {
  await scene.page.goto(scene.runtime.url(`/agents/${agentName}/sessions/${sessionId}`));
  const window = sessionWindow(scene.page, sessionId);
  await expect(window).toBeVisible();
  return { sessionId, window };
}

/** The prompt route answers with an event stream; drain it so the prompted turn has ended. */
export async function promptSession(
  scene: SessionMessageScene,
  sessionId: string,
  message: string
): Promise<void> {
  const response = await fetch(
    scene.runtime.url(sessionAPIPath(scene.workspaceId, sessionId, "/prompt")),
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

export async function sendFromComposer(
  scene: SessionMessageScene,
  party: SessionMessageParty,
  message: string
): Promise<void> {
  const ui = sessionWindowSelectors(party.window, scene.page);
  await ui.composerTextarea.fill(message);
  await ui.composerTextarea.press("Enter");
}

/** Waits until the daemon has persisted `text` in `sessionId`'s event stream. */
export async function waitForSessionEventText(
  scene: SessionMessageScene,
  sessionId: string,
  text: string
): Promise<void> {
  await expect
    .poll(async () => {
      const payload = await scene.runtime.requestJSON<unknown>(
        sessionAPIPath(scene.workspaceId, sessionId, "/events")
      );
      return JSON.stringify(payload);
    })
    .toContain(text);
}

/**
 * The open messages drawer content body. Inline mode portals into the session window; narrow
 * viewports (<960 px) render inside a Sheet portal on `document.body`, so `scope` accepts either
 * the window or `page`.
 */
export function messagesDrawer(scope: Locator | Page): Locator {
  return scope.getByTestId("session-messages-drawer");
}

/**
 * The resizable drawer dialog hosting the open messages content, including its header actions
 * (`Previous mark`, `Next mark`, close). Keep scroll/list queries on `messagesDrawer`.
 */
export function messagesDrawerDialog(scope: Locator | Page): Locator {
  const root = "page" in scope ? scope.page() : scope;
  return scope.getByRole("dialog").filter({ has: root.getByTestId("session-messages-drawer") });
}

/**
 * Selects drawer bubble(s) by direction matching `bodyText` inside their own `agent-message-body`,
 * never matching a quoted preview inside `agent-message-question`.
 */
export function drawerBubbleByBody(
  drawer: Locator,
  direction: "in" | "out",
  bodyText: string
): Locator {
  return drawer
    .locator(`[data-testid="agent-message-bubble"][data-direction="${direction}"]`)
    .filter({
      has: drawer.page().getByTestId("agent-message-body").filter({ hasText: bodyText }),
    });
}
