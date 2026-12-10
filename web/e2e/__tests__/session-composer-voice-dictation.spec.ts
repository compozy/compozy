import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Page } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import type { BrowserRuntime, WorkspacePayload } from "../fixtures/runtime";
import {
  startSpeechToTextServer,
  type SpeechToTextTestServer,
} from "../fixtures/speech-to-text-server";
import { expect, test as base } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";

// Invariant: with `session.voice.endpoint` set, the composer mic records from the browser, the
// daemon forwards the audio to the speech-to-text endpoint, and the transcript lands in the draft
// unsent; Esc discards a recording without any transcription request, and no prompt reaches the
// agent (ET-session-composer-voice-dictation).
// Owner: public session composer + daemon voice route. Copy, phases and error mapping are owned by
// the Vitest suites.

const agentName = "browser-lifecycle-agent";
const fixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_session_lifecycle_fixture.json"
);
const TRANSCRIPT = "Revisa o composer e adiciona um botão de anexar.";

const test = base.extend<{ speechToText: SpeechToTextTestServer }>({
  speechToText: async ({ browserName: _browserName }, use) => {
    const server = await startSpeechToTextServer(TRANSCRIPT);
    try {
      await use(server);
    } finally {
      await server.close();
    }
  },
  runtimeOptions: async ({ speechToText }, use) => {
    await use({
      seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] },
      voiceEndpoint: speechToText.endpoint,
    });
  },
});

// Chromium's fake capture device stands in for a microphone; it plays a tone, which is enough
// because the fake endpoint answers a fixed transcript.
test.use({
  launchOptions: {
    args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream"],
  },
  permissions: ["microphone"],
});

async function resolveWorkspace(runtime: BrowserRuntime): Promise<WorkspacePayload> {
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("Voice dictation walk requires a seeded workspace");
  return workspace;
}

async function openSession(page: Page, runtime: BrowserRuntime) {
  const workspace = await resolveWorkspace(runtime);
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await ensureProjectWorkspace(page, runtime);
  const created = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
  });
  const sessionId = created.session.id;
  await page.goto(runtime.url(`/agents/${agentName}/sessions/${sessionId}`));
  const win = sessionWindow(page, sessionId);
  await expect(win).toBeVisible();
  return win;
}

test("E2E-VOICE-001: live dictation streams text into the draft, and Esc discards it", async ({
  appPage,
  browserArtifacts,
  runtime,
  speechToText,
}) => {
  const promptRequests: string[] = [];
  appPage.on("request", request => {
    if (request.method() === "POST" && /\/prompt(s)?(\/|$|\?)/.test(request.url())) {
      promptRequests.push(request.url());
    }
  });
  const win = await openSession(appPage, runtime);
  const input = win.getByTestId("composer-input");
  const mic = win.getByTestId("composer-voice-button");
  await expect(mic).toBeVisible();

  await input.click();
  await appPage.keyboard.type("Rascunho:");

  await mic.click();
  const stop = win.getByTestId("composer-voice-done");
  await expect(stop).toBeVisible();
  await expect(win.getByTestId("composer-voice-level")).toBeVisible();
  // Live mode re-sends the recording every few seconds: interim text lands while recording.
  await expect(input).toHaveText(`Rascunho: ${TRANSCRIPT}`, { timeout: 15_000 });
  await expect(stop).toBeVisible();
  await browserArtifacts.captureScreenshot("voice-dictation-live-interim", appPage);
  await stop.click();

  await expect(mic).toBeVisible();
  await expect(input).toHaveText(`Rascunho: ${TRANSCRIPT}`);
  expect(speechToText.requests.length).toBeGreaterThanOrEqual(2);
  for (const request of speechToText.requests) {
    expect(request.contentType).toContain("multipart/form-data");
    expect(request.bytes).toBeGreaterThan(1_000);
  }
  await browserArtifacts.captureScreenshot("voice-dictation-transcript-in-draft", appPage);

  await mic.click();
  await expect(stop).toBeVisible();
  await expect(input).toHaveText(`Rascunho: ${TRANSCRIPT} ${TRANSCRIPT}`, { timeout: 15_000 });
  await appPage.keyboard.press("Escape");
  await expect(mic).toBeVisible();
  await expect(input).toHaveText(`Rascunho: ${TRANSCRIPT}`);
  expect(promptRequests).toEqual([]);
});

test("E2E-VOICE-002: General settings edits [session.voice]", async ({ appPage, runtime }) => {
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(appPage);
  await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
  const group = appPage.getByTestId("settings-page-general-voice");
  await expect(group).toBeVisible({ timeout: 20_000 });
  await expect(appPage.getByTestId("settings-page-general-voice-endpoint-input")).not.toHaveValue(
    ""
  );

  await appPage.getByTestId("settings-page-general-voice-language-select").selectOption("pt");
  await appPage.getByTestId("settings-page-general-voice-live-switch").click();
  await appPage.getByTestId("settings-page-general-save").click();

  await expect
    .poll(async () => {
      const general = await runtime.requestJSON<{
        config: { voice?: { language: string; live?: boolean } };
      }>("/api/settings/general");
      return general.config.voice;
    })
    .toMatchObject({ language: "pt", live: false });
});

test("E2E-VOICE-003: pause holds the recording without requests, and Enter finishes it", async ({
  appPage,
  browserArtifacts,
  runtime,
  speechToText,
}) => {
  const promptRequests: string[] = [];
  appPage.on("request", request => {
    if (request.method() === "POST" && /\/prompt(s)?(\/|$|\?)/.test(request.url())) {
      promptRequests.push(request.url());
    }
  });
  const win = await openSession(appPage, runtime);
  const input = win.getByTestId("composer-input");
  const mic = win.getByTestId("composer-voice-button");
  await expect(mic).toBeVisible();

  await mic.click();
  await expect(win.getByTestId("composer-voice-recording")).toBeVisible();
  await expect(input).toHaveText(TRANSCRIPT, { timeout: 15_000 });

  // The real MediaRecorder pauses; the meter freezes and no interim request leaves while paused.
  await win.getByTestId("composer-voice-pause").click();
  const resume = win.getByTestId("composer-voice-resume");
  await expect(resume).toBeVisible();
  await expect(win.getByTestId("composer-voice-level")).toHaveAttribute("data-frozen", "true");
  await browserArtifacts.captureScreenshot("voice-dictation-paused", appPage);
  // Pausing flushes at most one interim request; unpaused, six seconds would send two or more.
  const atPause = speechToText.requests.length;
  await appPage.waitForTimeout(6_000);
  expect(speechToText.requests.length - atPause).toBeLessThanOrEqual(1);

  await resume.click();
  await expect(win.getByTestId("composer-voice-pause")).toBeVisible();
  await appPage.keyboard.press("Enter");

  await expect(mic).toBeVisible();
  await expect(input).toHaveText(TRANSCRIPT);
  const finalUpload = speechToText.requests.at(-1);
  expect(finalUpload?.bytes ?? 0).toBeGreaterThan(speechToText.requests[0]?.bytes ?? 0);
  expect(promptRequests).toEqual([]);
});
