import path from "node:path";
import { fileURLToPath } from "node:url";

import { openSessionsCatalog } from "../fixtures/os-navigation";
import { profilesOperatorSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

const agentName = "browser-lifecycle-agent";
const fixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_session_lifecycle_fixture.json"
);

test.use({ runtimeOptions: { seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] } } });

// Invariant: bulk deletion removes selected active/stopped sessions while preserving unselected catalog members.
// Owner: public Sessions modal + daemon; reuse the existing browser lifecycle runtime seed.
for (const profile of ["default", "work"]) {
  test(`operator deletes selected sessions in ${profile} and preserves their neighbor`, async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    await ensureProjectWorkspace(appPage, runtime);
    const workspace =
      runtime.seeded.workspace ??
      (runtime.paths?.workspaceDir
        ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
        : null);
    if (!workspace) throw new Error("Bulk session walk requires a seeded workspace");
    if (profile !== "default") {
      await runtime.requestJSON("/api/profiles", {
        method: "POST",
        body: JSON.stringify({ name: profile, color: "#8e8eb5", icon: "circle" }),
      });
      await appPage.reload({ waitUntil: "domcontentloaded" });
      const profiles = profilesOperatorSelectors(appPage);
      await profiles.switcher.click();
      await profiles.switcherOption(profile).click();
    }
    const ids: string[] = [];
    for (let index = 0; index < 4; index++) {
      const { session } = await runtime.requestJSON<{ session: { id: string } }>(
        `/api/sessions?profile=${profile}`,
        {
          method: "POST",
          body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
        }
      );
      await expect
        .poll(async () => {
          const result = await runtime.requestJSON<{ session: { state: string } }>(
            `/api/workspaces/${workspace.id}/sessions/${session.id}?profile=${profile}`
          );
          return result.session.state;
        })
        .toBe("active");
      ids.push(session.id);
    }
    const neighborID = ids.pop()!;
    for (const id of ids.slice(0, 2)) {
      const base = `/api/workspaces/${workspace.id}/sessions/${id}`;
      const stopResponse = await appPage.request.post(
        runtime.url(`${base}/stop?profile=${profile}`)
      );
      expect(stopResponse.status(), await stopResponse.text()).toBe(204);
      await expect
        .poll(async () => {
          const payload = await runtime.requestJSON<{ session: { state: string } }>(
            `${base}?profile=${profile}`
          );
          return payload.session.state;
        })
        .toBe("stopped");
    }
    if (profile !== "default") {
      const wrongScope = await appPage.request.delete(
        runtime.url(`/api/workspaces/${workspace.id}/sessions/${ids[0]}?profile=default`)
      );
      expect(wrongScope.status()).toBe(404);
    }
    const catalog = await openSessionsCatalog(appPage);
    const filter = catalog.getByRole("searchbox", { name: "Filter sessions" });
    const filterBefore = await filter.boundingBox();
    for (const id of ids) {
      await catalog
        .getByTestId(`os-sessions-modal-session-${id}`)
        .click({ modifiers: ["ControlOrMeta"] });
    }
    await expect(catalog.getByTestId("os-sessions-modal-selection-count")).toHaveText("3 selected");
    // The selection bar preserves the host toolbar height: filtering stays in place.
    const filterAfter = await filter.boundingBox();
    expect(filterAfter?.y).toBe(filterBefore?.y);
    await browserArtifacts.captureScreenshot(`bulk-selection-${profile}`, appPage);
    await catalog.getByTestId("os-sessions-modal-selection-delete").click();
    await expect(appPage.getByRole("heading", { name: "Delete 3 sessions" })).toBeVisible();
    await browserArtifacts.captureScreenshot(`bulk-delete-confirm-${profile}`, appPage);
    await appPage.getByTestId("delete-dialog-confirm").click();
    await expect(appPage.getByTestId("delete-dialog")).toBeHidden();
    await expect(appPage.getByText("3 sessions deleted", { exact: true })).toBeVisible();
    for (const id of ids) {
      await expect(catalog.getByTestId(`os-sessions-modal-session-${id}`)).toHaveCount(0);
    }
    await expect(catalog).toBeVisible();
    await expect(catalog.getByTestId("os-sessions-modal-selection-bar")).toHaveCount(0);
    const remaining = await runtime.requestJSON<{ sessions: Array<{ id: string }> }>(
      `/api/sessions?workspace_id=${encodeURIComponent(workspace.id)}&archive=include&profile=${profile}`
    );
    expect(remaining.sessions.filter(session => ids.includes(session.id))).toEqual([]);
    expect(remaining.sessions.some(session => session.id === neighborID)).toBe(true);
    await expect(catalog.getByTestId(`os-sessions-modal-session-${neighborID}`)).toBeVisible();
    await browserArtifacts.captureScreenshot(`bulk-delete-complete-${profile}`, appPage);
  });
}

test("E2E-003: bulk Labels targets eligible roots only, skips children, and updates daemon truth", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  await ensureProjectWorkspace(appPage, runtime);
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("Bulk labels E2E requires a seeded workspace");

  // Seed Priority group + Urgent label.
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
  const lbl = await runtime.requestJSON<{ revision: string; label: { id: string } }>(
    "/api/session-labels/edits?profile=default",
    {
      method: "POST",
      body: JSON.stringify({
        op: "create_label",
        expected_revision: grp.revision,
        name: "Urgent",
        color: "#EF4444",
        group_id: grp.group.id,
      }),
    }
  );

  // Create two roots + one child under root1.
  const createSess = async (name: string, parent_session_id?: string) => {
    const res = await runtime.requestJSON<{ session: { id: string } }>(
      "/api/sessions?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          agent_name: agentName,
          workspace: workspace.id,
          name,
          ...(parent_session_id ? { parent_session_id } : {}),
        }),
      }
    );
    return res.session.id;
  };
  const root1 = await createSess("Bulk label root 1");
  const root2 = await createSess("Bulk label root 2");
  const child = await createSess("Bulk label child", root1);

  const catalog = await openSessionsCatalog(appPage);
  await catalog
    .getByTestId(`os-sessions-modal-session-${root1}`)
    .click({ modifiers: ["ControlOrMeta"] });
  await catalog
    .getByTestId(`os-sessions-modal-session-${root2}`)
    .click({ modifiers: ["ControlOrMeta"] });
  await expect(catalog.getByTestId("os-sessions-modal-selection-count")).toHaveText("2 selected");

  await catalog.getByTestId("os-sessions-modal-selection-labels").click();
  await expect(appPage.getByText("Urgent")).toBeVisible();
  await appPage.getByText("Urgent").click();
  await appPage.getByRole("button", { name: /Apply to 2 sessions/i }).click();
  await browserArtifacts.captureScreenshot("e2e-003-bulk-labels-applied", appPage);

  // Verify both roots received Urgent and child still refuses direct assignment with 409.
  for (const id of [root1, root2]) {
    await expect
      .poll(async () => {
        const res = await runtime.requestJSON<{ label_ids: string[] }>(
          `/api/workspaces/${workspace.id}/sessions/${id}/labels?profile=default`
        );
        return res.label_ids;
      })
      .toContain(lbl.label.id);
  }
  const childResp = await appPage.request.get(
    runtime.url(`/api/workspaces/${workspace.id}/sessions/${child}/labels?profile=default`)
  );
  expect(childResp.status()).toBe(409);
  const childErr = (await childResp.json()) as { code?: string };
  expect(childErr.code).toBe("session_label_root_required");
});
