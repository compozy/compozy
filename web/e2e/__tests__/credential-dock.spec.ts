import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Page } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

// E2E-003 of the credential approval spec. The daemon has a synthetic 1Password connection and no
// approval device. The mock agent calls `compozy__credential_request` for real. The key of the page
// is a real WebAuthn key in the virtual authenticator of Chromium, so the daemon checks a real
// signature. The command prints a value that its own text does not contain.
const fixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_credential_dock_fixture.json"
);
const agentName = "credential-dock";
const COMMAND_OUTPUT = "ran-42";

test.use({
  runtimeOptions: {
    credentialSource: true,
    modelsDevEnabled: false,
    seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] },
  },
});

/** A platform authenticator that confirms the person at once, as Touch ID does after a touch. */
async function addSystemCheck(page: Page): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
}

test("E2E-003: the first device approves a password in the dock and the session continues", async ({
  appPage,
  runtime,
}) => {
  const workspaceDir = runtime.paths?.workspaceDir;
  if (!workspaceDir) throw new Error("credential E2E requires an isolated runtime");
  // Keys exist for localhost, not for the loopback address that the fixtures open.
  const url = (pathname: string) => {
    const address = new URL(runtime.url(pathname));
    address.hostname = "localhost";
    return address.href;
  };
  const workspace = await runtime.resolveWorkspace(workspaceDir);
  await completeOnboardingIfPrompted(appPage);
  await addSystemCheck(appPage);

  await test.step("Vault sets up this device as the first one", async () => {
    await appPage.goto(url("/vault?tab=1password"));
    const connection = appPage.getByTestId("vault-one-password-connection");
    await expect(connection).toHaveAttribute("data-status", "connected", { timeout: 20_000 });
    await expect(connection).toContainText("Agents");
    await appPage.getByRole("button", { name: "Set up this device" }).click();
    const dialog = appPage.getByTestId("credential-device-setup");
    await dialog.getByRole("button", { name: "Continue" }).click();
    await expect(dialog).toContainText("can approve now.");
    await dialog.getByRole("button", { name: "Close" }).last().click();
  });

  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
  });
  const sessionURL = url(`/agents/${agentName}/sessions/${session.id}`);
  const dockOf = (page: Page) =>
    sessionWindow(page, session.id).getByTestId("session-credential-dock");
  const dock = dockOf(appPage);

  await test.step("the request of the agent waits above the composer, also after a reload", async () => {
    await appPage.goto(sessionURL);
    const ui = sessionWindowSelectors(sessionWindow(appPage, session.id), appPage);
    await ui.composerTextarea.fill("log in to the demo");
    await ui.composerTextarea.press("Enter");
    await expect(dock).toContainText("Use Demo?", { timeout: 20_000 });
    await expect(dock).toContainText("DEMO_PASSWORD");
    await expect(dock).toContainText("sh -c");
    await expect(dock).toContainText('The agent says: "Log in to the demo"');

    await appPage.reload();
    await expect(dock).toContainText("Use Demo?", { timeout: 20_000 });
    await expect(ui.composerTextarea).toBeEditable();
  });

  const second = await appPage.context().newPage();
  await second.goto(sessionURL);
  await expect(dockOf(second)).toContainText("Use Demo?", { timeout: 20_000 });

  await test.step("an approval shows its result in both windows", async () => {
    const approve = dock.getByRole("button", { name: "Approve" });
    await expect(approve).toBeEnabled();
    // The dock ignores a press in the first moment after its buttons appear.
    await appPage.waitForTimeout(500);
    await approve.click();
    await expect(dock).toContainText("Approved for one use");
    await expect(dockOf(second)).toContainText("Approved for one use", { timeout: 10_000 });
    await expect(dock).toHaveCount(0, { timeout: 15_000 });
  });

  await test.step("the session wakes and the command runs with the password", async () => {
    await expect(
      sessionWindow(appPage, session.id).getByText("The demo command finished.")
    ).toBeVisible({ timeout: 30_000 });
    const transcript = await runtime.requestJSON<unknown>(
      `/api/workspaces/${workspace.id}/sessions/${session.id}/transcript`
    );
    expect(JSON.stringify(transcript)).toContain(COMMAND_OUTPUT);
  });
});
