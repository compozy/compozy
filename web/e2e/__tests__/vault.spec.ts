import { execFile } from "node:child_process";
import { readFile } from "node:fs/promises";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Page } from "@playwright/test";

import { addSystemCheck, localhostURL } from "../fixtures/credential-devices";
import { sessionWindow } from "../fixtures/os-navigation";
import { sessionLifecycleSelectors, sessionWindowSelectors } from "../fixtures/selectors";
import type { BrowserRuntime, RuntimePaths } from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace, completeOnboardingIfPrompted } from "../fixtures/workspace";

const execFileAsync = promisify(execFile);

const sensitivePattern =
  /compozy_claim_[a-z0-9._-]+|["']claim_token["']\s*:\s*["']?[a-z0-9._-]{8,}|(?:authorization\s*:\s*bearer|bearer)\s+["']?[a-z0-9._-]{8,}|(?:api[_-]?key|bearer[_-]?token|mcp[_-]?auth|oauth[_-]?(?:access(?:[_-]?token)?|client(?:[_-]?secret)?|refresh(?:[_-]?token)?|secret|token)|pkce[_-]?(?:challenge|secret|verifier)|provider[_-]?credential|browser-settings-secret)\s*[:=]\s*["']?[a-z0-9._:-]{8,}/i;

// Invariant: session-secret deletion and provider-secret lifecycle preserve metadata-only reads.
// Owner: the real vault route; session cleanup precedes provider seeding on the same runtime.
test("operator deletes a session-scoped secret then stores and deletes a vault secret without plaintext readback", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  await test.step("operator can inspect and delete a session-scoped vault secret from the vault route", async () => {
    const ref = "vault:sessions/browser_e2e_vault/api_key";

    await runtime.requestJSON<{ secret: { ref: string } }>("/api/vault/secrets", {
      method: "PUT",
      body: JSON.stringify({
        ref,
        kind: "api_key",
        secret_value: "browser-e2e-vault-token",
      }),
    });

    try {
      await ensureProjectWorkspace(appPage, runtime);
      await appPage.goto(runtime.url("/vault"), { waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));

      await expect(appPage.getByTestId("vault-shell")).toBeVisible({ timeout: 20_000 });
      await expect(appPage.getByTestId("vault-page-list")).toBeVisible();
      await expect(appPage.getByTestId(`vault-secrets-delete-${ref}`)).toBeVisible();

      await appPage.getByTestId(`vault-secrets-delete-${ref}`).click();
      await expect(appPage.getByTestId("settings-vault-delete")).toBeVisible();
      await expect(appPage.getByTestId("settings-vault-delete-description")).toContainText(ref);
      await confirmVaultSecretDelete(appPage, ref);

      await expect(appPage.getByText("Deleted api_key")).toBeVisible();
      await expect(appPage.getByTestId(`vault-secrets-delete-${ref}`)).not.toBeVisible();

      const payload = await runtime.requestJSON<{ secrets: Array<{ ref: string }> }>(
        "/api/vault/secrets?namespace=sessions"
      );
      expect(payload.secrets.some(secret => secret.ref === ref)).toBe(false);
      await browserArtifacts.captureScreenshot("tc-func-013-vault-list-delete", appPage);
    } finally {
      await deleteVaultSecretIfPresent(
        runtime.url(`/api/vault/secrets?ref=${encodeURIComponent(ref)}`)
      );
    }
  });
  await test.step("operator stores and deletes a vault secret without plaintext readback", async () => {
    assertLaunchRuntime(runtime, "vault lifecycle");

    const secretTitle = `browser-settings-secret-${Date.now()}`;
    const secretRef = `vault:providers/${secretTitle}`;
    const secretValue = "browser-settings-secret-value-11";

    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url("/vault"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
    await expect(appPage.getByTestId("vault-shell")).toBeVisible({ timeout: 20_000 });
    await expect(appPage.getByTestId("vault-page-create")).toBeVisible();

    await appPage.getByTestId("vault-page-create").click();
    await expect(appPage.getByTestId("settings-vault-editor")).toBeVisible();
    await expect(appPage.getByTestId("settings-vault-editor-save")).toBeDisabled();
    // A bare name is saved under the vault: prefix without the user typing it.
    await appPage
      .getByTestId("settings-vault-editor-ref-input")
      .fill(secretRef.slice("vault:".length));
    await expect(appPage.getByTestId("settings-vault-editor-ref-preview")).toContainText(secretRef);
    await appPage.getByText("More options").click();
    await appPage.getByTestId("settings-vault-editor-kind-input").fill("api_key");
    await appPage.getByLabel("Secret value").fill(secretValue);
    await expect(appPage.getByTestId("settings-vault-editor-save")).toBeEnabled();
    await appPage.getByTestId("settings-vault-editor-save").click();

    await expect(appPage.getByTestId("settings-vault-editor")).toBeHidden();
    await expect(appPage.getByText(`Saved ${secretTitle}`)).toBeVisible();
    await expect(appPage.locator("body")).not.toContainText(secretValue);

    await selectVaultNamespace(appPage, "providers");
    await appPage.getByTestId("vault-page-prefix").fill(secretRef);
    await expect(appPage.getByTestId("vault-secrets-row")).toHaveCount(1);
    await expect(appPage.getByTestId("vault-secrets-row")).toContainText(secretTitle);
    await expect(appPage.getByTestId("vault-secrets-row")).toContainText("api_key");
    await expect(appPage.getByTestId("vault-secrets-row")).not.toContainText(secretValue);

    const httpMetadata = await runtime.requestJSON<unknown>(
      `/api/vault/secrets/metadata?ref=${encodeURIComponent(secretRef)}`
    );
    const udsMetadata = await requestOperatorJSON<unknown>(
      runtime,
      `/api/vault/secrets/metadata?ref=${encodeURIComponent(secretRef)}`
    );
    const cliMetadata = await runCLIJSON(runtime.paths, ["vault", "get", secretRef, "-o", "json"]);
    const cliList = await runCLIJSON(runtime.paths, [
      "vault",
      "list",
      "--namespace",
      "providers",
      "--prefix",
      secretRef,
      "-o",
      "json",
    ]);

    const snapshot = {
      http_metadata: httpMetadata,
      uds_metadata: udsMetadata,
      cli_metadata: cliMetadata,
      cli_list: cliList,
      ui_row_count: await appPage.getByTestId("vault-secrets-row").count(),
    };
    expect(JSON.stringify(snapshot)).not.toContain(secretValue);
    expect(JSON.stringify(snapshot)).not.toMatch(sensitivePattern);
    await runtime.artifactCollector.captureJSON("browser_api_snapshots", snapshot);
    await browserArtifacts.captureScreenshot("vault-lifecycle-desktop", appPage);
    await captureVaultViewportMatrix(appPage, browserArtifacts, runtime);

    await appPage.getByTestId(`vault-secrets-delete-${secretRef}`).click();
    await expect(appPage.getByTestId("settings-vault-delete")).toBeVisible();
    await expect(appPage.getByTestId("settings-vault-delete-description")).toContainText(secretRef);
    await confirmVaultSecretDelete(appPage, secretRef);

    await expect(appPage.getByText(`Deleted ${secretTitle}`)).toBeVisible();
    await expect(appPage.getByTestId("vault-secrets-row")).toHaveCount(0);

    const deletedResponse = await appPage.request.get(
      runtime.url(`/api/vault/secrets/metadata?ref=${encodeURIComponent(secretRef)}`)
    );
    expect(deletedResponse.status()).toBe(404);

    await browserArtifacts.persist(appPage);
    await assertNoVaultSensitiveLeak(appPage, runtime, [secretValue]);
  });
});

test("the browser namespace isolates Browser secrets in Vault", async ({ appPage, runtime }) => {
  const suffix = Date.now();
  const browserRef = `vault:browser/preview-${suffix}`;
  const otherRef = `vault:providers/other-${suffix}`;
  const refs = [browserRef, otherRef];
  try {
    for (const ref of refs) {
      await runtime.requestJSON("/api/vault/secrets", {
        method: "PUT",
        body: JSON.stringify({ ref, kind: "api_key", secret_value: "namespace-fixture-value" }),
      });
    }
    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url("/vault"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appPage.getByTestId(`vault-secrets-delete-${browserRef}`);
    const other = appPage.getByTestId(`vault-secrets-delete-${otherRef}`);
    await expect(browser).toBeVisible({ timeout: 20_000 });
    await expect(other).toBeVisible();
    await selectVaultNamespace(appPage, "browser");
    await expect.poll(() => new URL(appPage.url()).searchParams.get("namespace")).toBe("browser");
    await expect(other).toHaveCount(0);
    await expect(browser).toBeVisible();
  } finally {
    await Promise.all(
      refs.map(ref =>
        deleteVaultSecretIfPresent(runtime.url(`/api/vault/secrets?ref=${encodeURIComponent(ref)}`))
      )
    );
  }
});

// E2E-002 of the credential approval spec. The daemon starts with a synthetic 1Password connection.
// The mock agent asks for the password and uses it for real. The second device is a page that runs
// as the desktop app, with its own authenticator, because two browsers at one address look the same.
test.describe("Vault → 1Password", () => {
  const agentName = "credential-dock";
  const token = "synthetic-e2e-service-account-token";
  test.use({
    runtimeOptions: {
      credentialSource: true,
      modelsDevEnabled: false,
      seed: {
        mockAgents: [
          {
            fixturePath: path.resolve(
              path.dirname(fileURLToPath(import.meta.url)),
              "../../../internal/testutil/acpmock/testdata/browser_credential_dock_fixture.json"
            ),
            fixtureAgent: agentName,
          },
        ],
      },
    },
  });

  test("E2E-002: the operator connects 1Password, confirms a second device and revokes access", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    assertLaunchRuntime(runtime, "1Password lifecycle");
    const vaultURL = localhostURL(runtime, "/vault?tab=1password");
    const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
    await completeOnboardingIfPrompted(appPage);
    await addSystemCheck(appPage);
    const connection = appPage.getByTestId("vault-one-password-connection");
    const devices = appPage.getByTestId("vault-one-password-devices");
    const access = appPage.getByTestId("vault-one-password-access");

    await test.step("a disconnected profile connects again with a token", async () => {
      await appPage.goto(vaultURL);
      await expect(connection).toHaveAttribute("data-status", "connected", { timeout: 20_000 });
      await connection.getByRole("button", { name: "Disconnect" }).click();
      await appPage.getByRole("dialog").getByRole("button", { name: "Disconnect" }).click();
      await expect(connection).toHaveAttribute("data-status", "disconnected");

      await connection.getByLabel("Service account token").fill(token);
      await connection.getByRole("button", { name: "Connect", exact: true }).click();
      await expect(connection).toHaveAttribute("data-status", "connected");
      await expect(connection).toContainText("Agents");
    });

    await test.step("the first device confirms the second one with the same code", async () => {
      await setUpDevice(appPage, "can approve now.");
      await expect(devices.getByText("This device", { exact: true })).toBeVisible();

      const desktop = await appPage.context().newPage();
      await desktop.addInitScript(() => {
        window.compozyShell = {
          platform: "darwin",
          on: () => () => undefined,
          globalShortcuts: { sync: async () => [], status: async () => [] },
        };
      });
      await addSystemCheck(desktop);
      await desktop.goto(vaultURL);
      await setUpDevice(desktop, "Confirm this code on a device that already approves.");
      const code = desktop
        .getByTestId("vault-one-password-devices")
        .locator('[data-slot="key-fingerprint"]');
      const card = devices.getByTestId(/^credential-device-confirm-/);
      // The page waits without a reload, so the interval of the list shows the device.
      await expect(card).toBeVisible({ timeout: 20_000 });
      expect(withoutSpaces(await card.innerText())).toContain(
        withoutSpaces(await code.innerText())
      );
      await browserArtifacts.captureScreenshot("credential-vault-confirm", appPage);
      await card.getByRole("button", { name: "Codes match" }).click();
      await expect(card).toHaveCount(0);
      await expect(devices.getByText("Can approve", { exact: true })).toHaveCount(2);
      await desktop.close();
    });

    await test.step("the agent uses a password that the operator approved for some hours", async () => {
      const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
        method: "POST",
        body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
      });
      await appPage.goto(localhostURL(runtime, `/agents/${agentName}/sessions/${session.id}`));
      const view = sessionWindow(appPage, session.id);
      const composer = sessionWindowSelectors(view, appPage).composerTextarea;
      await composer.fill("log in to the demo");
      await composer.press("Enter");
      const dock = view.getByTestId("session-credential-dock");
      await expect(dock).toContainText("Use Demo?", { timeout: 20_000 });
      await dock.getByRole("combobox", { name: "How long the approval lasts" }).click();
      await appPage.getByRole("option", { name: "4 hours" }).click();
      // The dock ignores a press in the first moment after its buttons appear.
      await appPage.waitForTimeout(500);
      await dock.getByRole("button", { name: "Approve" }).click();
      await expect(view.getByText("The demo command finished.")).toBeVisible({
        timeout: 30_000,
      });
    });

    await test.step("Vault shows the access, revokes it and keeps the use in the history", async () => {
      await appPage.goto(vaultURL);
      const grant = access.getByTestId(/^credential-access-/);
      await expect(grant).toContainText("Demo", { timeout: 20_000 });
      await expect(grant).toContainText("1 use");
      await browserArtifacts.captureScreenshot("credential-vault-access", appPage);
      await grant.getByRole("button", { name: "Revoke Demo" }).click();
      await expect(access).toContainText("Nothing is open now.");

      const use = access.getByTestId(/^credential-use-/);
      await expect(use).toHaveCount(1);
      await expect(use).toContainText("Demo");
      await expect(use).toContainText("sh -c");
      await expect(use).toContainText("Delivered");
    });

    await browserArtifacts.persist(appPage);
    await assertNoVaultSensitiveLeak(appPage, runtime, [token, "synthetic-credential-fixture"]);
  });
});

/** Runs the setup of the page until it shows its result, then closes the dialog. */
async function setUpDevice(page: Page, result: string): Promise<void> {
  await page.getByRole("button", { name: "Set up this device" }).click();
  const dialog = page.getByTestId("credential-device-setup");
  await dialog.getByRole("button", { name: "Continue" }).click();
  await expect(dialog).toContainText(result);
  await dialog.getByRole("button", { name: "Close" }).last().click();
}

const withoutSpaces = (text: string) => text.replace(/\s+/g, "");

async function deleteVaultSecretIfPresent(url: string) {
  const response = await fetch(url, { method: "DELETE" });
  if (response.ok || response.status === 404) return;
  const body = await response.text();
  throw new Error(`cleanup delete vault secret failed with ${response.status}: ${body.trim()}`);
}

async function confirmVaultSecretDelete(page: Page, ref: string): Promise<void> {
  const typingInput = page.getByTestId("settings-vault-delete-confirm-typing");
  if (await typingInput.isVisible().catch(() => false)) {
    // Typed confirmation asks for the friendly name (last ref segment), not the full ref.
    await typingInput.fill(ref.split("/").at(-1) ?? ref);
  }
  await page.getByTestId("settings-vault-delete-confirm").click();
}

async function selectVaultNamespace(page: Page, namespace: string): Promise<void> {
  await page.getByTestId("vault-list-filters-add").click();
  const namespaceField = page.getByRole("option", { name: "Namespace", exact: true });
  await namespaceField.hover();
  const namespaceOption = page.getByRole("option", { name: namespace, exact: true });
  await expect(namespaceOption).toBeVisible();
  await namespaceOption.click();
}

function assertLaunchRuntime(
  runtime: BrowserRuntime,
  context: string
): asserts runtime is BrowserRuntime & { paths: RuntimePaths } {
  if (!runtime.paths) {
    throw new Error(`${context} checks require launch-mode runtime paths.`);
  }
}

async function requestOperatorJSON<T>(
  runtime: BrowserRuntime & { paths: RuntimePaths },
  pathname: string,
  init?: RequestInit
): Promise<T> {
  if (!runtime.requestOperatorJSON) {
    throw new Error(`operator request ${pathname} requires UDS support`);
  }
  return await runtime.requestOperatorJSON<T>(pathname, init);
}

async function runCLIJSON(paths: RuntimePaths, args: string[]): Promise<unknown> {
  const { stdout } = await execFileAsync(paths.cliShim, args, { env: cliEnv(paths) });
  return JSON.parse(extractJSON(stdout)) as unknown;
}

function extractJSON(stdout: string): string {
  const trimmed = stdout.trim();
  const objectIndex = trimmed.indexOf("{");
  const arrayIndex = trimmed.indexOf("[");
  const start = [objectIndex, arrayIndex].filter(index => index >= 0).sort((a, b) => a - b)[0];
  if (start === undefined) {
    throw new Error(`CLI output did not contain JSON: ${stdout}`);
  }

  const stack = [trimmed[start] === "{" ? "}" : "]"];
  let inString = false;
  let escaping = false;
  for (let index = start + 1; index < trimmed.length; index += 1) {
    const char = trimmed[index];
    if (inString) {
      if (escaping) {
        escaping = false;
        continue;
      }
      if (char === "\\") {
        escaping = true;
        continue;
      }
      if (char === '"') {
        inString = false;
      }
      continue;
    }
    if (char === '"') {
      inString = true;
      continue;
    }
    if (char === "{") {
      stack.push("}");
      continue;
    }
    if (char === "[") {
      stack.push("]");
      continue;
    }
    if (char === "}" || char === "]") {
      const expected = stack.pop();
      if (expected !== char) {
        throw new Error(`CLI output did not contain balanced JSON: ${stdout}`);
      }
      if (stack.length === 0) {
        return trimmed.slice(start, index + 1);
      }
    }
  }

  throw new Error(`CLI output did not contain balanced JSON: ${stdout}`);
}

function cliEnv(paths: RuntimePaths): NodeJS.ProcessEnv {
  return {
    ...process.env,
    COMPOZY_HOME: paths.homeDir,
    HOME: paths.operatorHomeDir,
    PATH: [path.dirname(paths.cliShim), process.env.PATH ?? ""]
      .filter(Boolean)
      .join(path.delimiter),
  };
}

async function captureVaultViewportMatrix(
  appPage: Page,
  browserArtifacts: { captureScreenshot: (name: string, page?: Page) => Promise<unknown> },
  runtime: BrowserRuntime
): Promise<void> {
  const sessionUI = sessionLifecycleSelectors(appPage);
  for (const width of [375, 768, 1280]) {
    await appPage.setViewportSize({ width, height: 820 });
    await appPage.goto(runtime.url("/vault"), { waitUntil: "domcontentloaded" });
    await expect(appPage.getByTestId("vault-shell")).toBeVisible();
    await expect(sessionUI.osDesktop).toBeVisible();
    await browserArtifacts.captureScreenshot(`vault-viewport-${width}`, appPage);
  }
}

async function assertNoVaultSensitiveLeak(
  appPage: Page,
  runtime: BrowserRuntime,
  explicitSecrets: string[]
): Promise<void> {
  await expect(appPage.locator("body")).not.toContainText(sensitivePattern);
  for (const secret of explicitSecrets) {
    await expect(appPage.locator("body")).not.toContainText(secret);
  }

  const payloads = [
    await readFileIfExists(runtime.artifactCollector.artifactPath("browser_console")),
    await readFileIfExists(runtime.artifactCollector.artifactPath("browser_network")),
    await readFileIfExists(runtime.artifactCollector.artifactPath("browser_route_state")),
    await readFileIfExists(runtime.artifactCollector.artifactPath("browser_api_snapshots")),
  ];
  for (const payload of payloads) {
    expect(payload).not.toMatch(sensitivePattern);
    for (const secret of explicitSecrets) {
      expect(payload).not.toContain(secret);
    }
  }
  if (runtime.paths?.daemonLog) {
    const daemonLog = await readFileIfExists(runtime.paths.daemonLog);
    expect(daemonLog).not.toMatch(sensitivePattern);
    for (const secret of explicitSecrets) {
      expect(daemonLog).not.toContain(secret);
    }
  }
}

async function readFileIfExists(filePath: string): Promise<string> {
  try {
    return await readFile(filePath, "utf8");
  } catch (error) {
    const nodeError = error as NodeJS.ErrnoException;
    if (nodeError.code === "ENOENT") {
      return "";
    }
    throw error;
  }
}
