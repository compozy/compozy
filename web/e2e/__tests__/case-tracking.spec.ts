import type { Page } from "@playwright/test";

import {
  caseAgents,
  checkNow,
  openCase,
  openWorkspace,
  pickProposal,
  readCase,
  startWatcher,
} from "../fixtures/cases";
import { appWindow, sessionWindow } from "../fixtures/os-navigation";
import type { BrowserRuntime } from "../fixtures/runtime";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

// Invariant: an operator follows one alert from its source to its end on the case screens, and
// the screens say only what the daemon recorded (E2E-001 to E2E-007).
// Owner: public daemon surfaces + the case routes; line shapes and refusals are Vitest's.

const SIGNAL = {
  key: "CHECKOUT-1",
  title: "Checkout fails",
  url: "https://alerts.example.test/checkout/1",
};

/** A case with a picked investigation: one attempt that failed and one that worked. */
async function investigatedCase(page: Page, runtime: BrowserRuntime) {
  const workspace = await openWorkspace(page, runtime);
  const instance = await startWatcher(runtime, workspace.id, "case-watch", [
    { id: "incoming", items: [SIGNAL] },
  ]);
  const caseId = await openCase(runtime, instance, SIGNAL.title);
  await pickProposal(runtime, instance);
  await expect
    .poll(async () => {
      const read = await readCase(runtime, caseId);
      return read.steps
        .flatMap(step => step.attempts)
        .filter(attempt => attempt.session?.agent_name === "case-worker")
        .map(attempt => attempt.status)
        .sort();
    })
    .toEqual(["completed", "failed"]);
  return { workspace, caseId };
}

async function showCase(page: Page, runtime: BrowserRuntime, caseId: string) {
  await page.goto(runtime.url(`/cases/${caseId}`), { waitUntil: "domcontentloaded" });
  const win = appWindow(page, "dashboard");
  await expect(win.getByRole("heading", { level: 1, name: SIGNAL.title })).toBeVisible();
  return win;
}

test.describe("an investigated alert", () => {
  test.use({ runtimeOptions: caseAgents("case-watch", "case-worker") });

  test("E2E-001: the alert URL leads to the case, its path and a session, and back", async ({
    appPage,
    runtime,
  }) => {
    const { caseId } = await investigatedCase(appPage, runtime);
    await appPage.goto(runtime.url("/cases"), { waitUntil: "domcontentloaded" });
    const win = appWindow(appPage, "dashboard");

    await win.getByRole("searchbox", { name: "Search by key, title or URL" }).fill(SIGNAL.url);
    await win.getByRole("link", { name: new RegExp(`^Open case: ${SIGNAL.title}`) }).click();

    await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/cases/${caseId}`);
    const chapter = win.locator("[data-chapter]").nth(1);
    await chapter.hover();
    await chapter.getByRole("link", { name: "Open session" }).first().click();
    await expect.poll(() => new URL(appPage.url()).pathname).toMatch(/session/);
    await expect(appWindow(appPage, "session")).toBeVisible();
    await appPage.goBack();

    await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/cases/${caseId}`);
    await expect(win.getByRole("heading", { level: 1, name: SIGNAL.title })).toBeVisible();
  });

  test("E2E-002: a failure behind the path shows closed, and opens with its error", async ({
    appPage,
    runtime,
  }) => {
    const { caseId } = await investigatedCase(appPage, runtime);
    const win = await showCase(appPage, runtime, caseId);
    const group = win.locator('[data-testid^="group-"]').filter({ hasText: "failed" });
    await expect(win.getByRole("button", { name: /On the way.*1 failure/ })).toBeVisible();
    await expect(group).toHaveAttribute("aria-expanded", "false");

    await group.click();
    await win.locator("button[data-attempt]").filter({ hasText: "Failed" }).first().click();

    await expect(win.getByText("Failed because")).toBeVisible();
    await expect(win.getByText(/checkout probe was rejected/)).toBeVisible();
  });

  test("E2E-006: the selection and the filter survive a change of view and a copied link", async ({
    appPage,
    runtime,
  }) => {
    // A selection past the loaded page needs over 20 attempts; the route suite owns that case.
    const { caseId } = await investigatedCase(appPage, runtime);
    const win = await showCase(appPage, runtime, caseId);
    await win.locator('[data-testid^="group-"]').filter({ hasText: "failed" }).click();
    const failed = win.locator("button[data-attempt]").filter({ hasText: "Failed" }).first();
    await failed.click();
    const selected = () => new URL(appPage.url()).searchParams.get("attempt");
    await expect.poll(selected).not.toBeNull();
    const attempt = selected();

    await win.getByRole("button", { name: "All events" }).click();
    await expect.poll(selected).toBe(attempt);
    await win.getByRole("button", { name: "Path" }).click();
    await expect(win.locator(`button[data-attempt="${attempt}"]`)).toHaveAttribute(
      "aria-expanded",
      "true"
    );

    await win.getByRole("button", { name: "All events" }).click();
    await win.getByRole("button", { name: /Events shown/ }).click();
    await appPage.getByRole("menuitemcheckbox", { name: "Failed" }).click();
    await appPage.keyboard.press("Escape");
    await expect.poll(() => new URL(appPage.url()).search).toContain("kind=");
    const link = appPage.url();

    await appPage.goto(runtime.url("/cases"), { waitUntil: "domcontentloaded" });
    await appPage.goto(link, { waitUntil: "domcontentloaded" });

    await expect(win.getByRole("button", { name: /Events shown/ })).toContainText("1");
    await expect.poll(selected).toBe(attempt);
    await win.getByRole("button", { name: "Path" }).click();
    await expect(win.locator(`button[data-attempt="${attempt}"]`)).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  });

  test("E2E-004: a deleted session is a visible gap in the path and in All events", async ({
    appPage,
    runtime,
  }) => {
    // The expired period of this journey has no public surface: the daemon never records it.
    const { workspace, caseId } = await investigatedCase(appPage, runtime);
    const read = await readCase(runtime, caseId);
    const sessionId = read.steps
      .flatMap(step => step.attempts)
      .find(
        attempt => attempt.session?.agent_name === "case-worker" && attempt.status === "completed"
      )?.session?.session_id;
    if (!sessionId) throw new Error("The completed attempt must name its session");
    const removed = await fetch(
      runtime.url(`/api/workspaces/${workspace.id}/sessions/${sessionId}`),
      { method: "DELETE" }
    );
    expect(removed.status).toBe(204);

    const win = await showCase(appPage, runtime, caseId);
    await win.getByRole("button", { name: /On the way/ }).click();
    await expect(win.getByText("Session deleted").first()).toBeVisible();
    await win.getByRole("button", { name: "All events" }).click();

    await expect(win.getByText("Session deleted").first()).toBeVisible();
  });
});

test.describe("an open alert", () => {
  test.use({ runtimeOptions: caseAgents("case-watch") });

  test("E2E-007: the operator states a result, undoes it, and both facts stay", async ({
    appPage,
    runtime,
  }) => {
    const workspace = await openWorkspace(appPage, runtime);
    const instance = await startWatcher(runtime, workspace.id, "case-watch", [
      { id: "incoming", items: [SIGNAL] },
    ]);
    const caseId = await openCase(runtime, instance, SIGNAL.title);
    const win = await showCase(appPage, runtime, caseId);

    await win.getByRole("button", { name: "State result" }).click();
    await appPage.getByRole("menuitem", { name: "Resolved" }).click();
    const form = appPage.getByRole("form", { name: "Resolved" });
    await form.getByRole("textbox", { name: "Note (optional)" }).fill("Restarted the gateway");
    await form.getByRole("button", { name: "Mark as resolved" }).click();

    await expect(win.getByText(/Stated by you/).first()).toBeVisible();
    await expect(win.getByRole("button", { name: "Withdraw result" })).toBeFocused();
    await appPage.getByRole("button", { name: "Undo" }).click();
    await expect(win.getByRole("button", { name: "State result" })).toBeVisible();

    const notice = appPage.locator("[data-sonner-toast]").filter({ hasText: "Result withdrawn" });
    const allEvents = win.getByRole("button", { name: "All events" });
    await expect(notice).toBeVisible();
    await allEvents.click();
    await expect(allEvents).toHaveAttribute("aria-pressed", "true");
    await expect(notice).toBeVisible();
    await expect(win.getByText("Result withdrawn").first()).toBeVisible();
    await expect(win.getByText("Restarted the gateway").first()).toBeVisible();
  });
});

test.describe("a session that waits for the operator", () => {
  test.use({ runtimeOptions: caseAgents("case-asker") });

  test("E2E-003: answering the waiting session removes the notice", async ({
    appPage,
    runtime,
  }) => {
    const workspace = await openWorkspace(appPage, runtime);
    const signal = { key: "PERMIT-1", title: SIGNAL.title };
    const instance = await startWatcher(runtime, workspace.id, "case-asker", [
      { id: "incoming", items: [signal] },
    ]);
    const caseId = await openCase(runtime, instance, signal.title);
    await pickProposal(runtime, instance);
    await expect.poll(async () => (await readCase(runtime, caseId)).state).toBe("needs_operator");

    const win = await showCase(appPage, runtime, caseId);
    const notice = win
      .getByRole("status")
      .filter({ has: appPage.getByRole("link", { name: "Open session" }) });
    await notice.getByRole("link", { name: "Open session" }).click();
    await expect.poll(() => new URL(appPage.url()).pathname).toMatch(/session/);
    const sessionId = new URL(appPage.url()).pathname.split("/").at(-1) ?? "";
    await sessionWindowSelectors(sessionWindow(appPage, sessionId)).permissionAllowOnce.click();
    await expect
      .poll(async () => (await readCase(runtime, caseId)).state)
      .not.toBe("needs_operator");
    await appPage.goBack();

    await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/cases/${caseId}`);
    await expect(notice).toHaveCount(0);
    await win.getByRole("button", { name: "Lanes" }).click();
    await expect(win.getByRole("button", { name: /^Waited .+ for you$/ })).toBeVisible();
  });
});

test.describe("a day of quiet heartbeats", () => {
  test.use({ runtimeOptions: caseAgents("case-watch") });

  async function quietWithFailure(
    page: Page,
    runtime: BrowserRuntime,
    sources: Parameters<typeof startWatcher>[3]
  ) {
    const workspace = await openWorkspace(page, runtime);
    const instance = await startWatcher(runtime, workspace.id, "case-watch", sources);
    let checked = false;
    await expect
      .poll(async () => {
        // A gated check records nothing; after one that ran, only the read is repeated.
        checked ||= Boolean((await checkNow(runtime, instance)).occurrence_id);
        const since = new Date(Date.now() - 3_600_000).toISOString();
        const read = await runtime.requestJSON<{ source_failures: unknown[] }>(
          `/api/agent-instances/quiet-check-ins?since=${encodeURIComponent(since)}`
        );
        return read.source_failures.length;
      })
      .toBeGreaterThan(0);
    await page.goto(runtime.url("/quiet-heartbeats"), { waitUntil: "domcontentloaded" });
    const win = appWindow(page, "dashboard");
    await expect(win.getByText("1 source couldn't be checked")).toBeVisible();
    await expect(
      win.getByText("An empty result from this period does not mean that nothing happened.")
    ).toBeVisible();
    return win;
  }

  test("E2E-005: a failed source stands out on a day with no model call", async ({
    appPage,
    runtime,
  }) => {
    const win = await quietWithFailure(appPage, runtime, [{ id: "alerts", items: null }]);

    await expect(win.getByText("Source failed").first()).toBeVisible();
  });

  test("E2E-005: it also stands out when its heartbeat called a model", async ({
    appPage,
    runtime,
  }) => {
    const win = await quietWithFailure(appPage, runtime, [
      { id: "alerts", items: null },
      { id: "incoming", items: [SIGNAL] },
    ]);

    // The daemon can add a quiet heartbeat of its own, so only the row of the model call is certain.
    await win.getByRole("button", { name: /Failed sources/ }).click();
    await expect(win.getByText(/called a model/).first()).toBeVisible();
  });
});
