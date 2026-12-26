import path from "node:path";
import { fileURLToPath } from "node:url";

import { sessionWindow } from "../fixtures/os-navigation";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

const agentName = "browser-lifecycle-agent";
const fixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_session_lifecycle_fixture.json"
);
test.use({ runtimeOptions: { seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] } } });

// The real native voice inventory varies by CI host. Replace only the platform speech boundary;
// the session transcript, eligibility, buttons, queue, scope and composer remain real.
test("read aloud uses a local voice without submitting another prompt", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  await appPage.addInitScript(() => {
    class Utterance {
      onstart: (() => void) | null = null;
      onend: (() => void) | null = null;
      constructor(readonly text: string) {}
    }
    const calls: string[] = [];
    const synth = Object.assign(new EventTarget(), {
      getVoices: () => [
        { voiceURI: "remote", name: "Remote", lang: "en-US", localService: false },
        { voiceURI: "local", name: "Local", lang: "en-US", localService: true },
      ],
      speak: (utterance: Utterance & { voice: { voiceURI: string } }) => {
        calls.push(`speak:${utterance.voice.voiceURI}:${utterance.text}`);
        utterance.onstart?.();
      },
      pause: () => calls.push("pause"),
      resume: () => calls.push("resume"),
      cancel: () => calls.push("cancel"),
    });
    Object.defineProperty(window, "SpeechSynthesisUtterance", { value: Utterance });
    Object.defineProperty(window, "speechSynthesis", { value: synth });
    Object.defineProperty(window, "__speechTestCalls", { value: calls });
  });
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("Read aloud requires a seeded workspace");
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await ensureProjectWorkspace(appPage, runtime);
  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
  });
  await appPage.goto(runtime.url(`/agents/${agentName}/sessions/${session.id}`));
  const win = sessionWindow(appPage, session.id);
  await expect(win).toBeVisible();
  const input = win.getByTestId("composer-input");
  await input.click();
  await appPage.keyboard.type("e2e first message");
  await appPage.keyboard.press("Enter");
  await expect(win.getByText("Session ready.", { exact: true })).toBeVisible();
  const read = win.getByTestId("assistant-message-read-aloud");
  await expect(read).toBeEnabled();
  const promptRequests: string[] = [];
  appPage.on("request", request => {
    if (request.method() === "POST" && /\/prompt(s)?(\/|$|\?)/.test(request.url())) {
      promptRequests.push(request.url());
    }
  });
  await read.click();
  const controls = win.getByTestId("session-speech-controls");
  await expect(controls.getByRole("status")).toHaveText("Reading aloud");
  await browserArtifacts.captureScreenshot("assistant-read-aloud-playing", appPage);
  await controls.getByRole("button", { name: "Pause reading" }).click();
  await expect(controls.getByRole("status")).toHaveText("Reading paused");
  await controls.getByRole("button", { name: "Resume reading" }).click();
  await controls.getByRole("button", { name: "Stop reading" }).click();
  await expect(controls).toHaveCount(0);
  expect(await appPage.evaluate(() => Reflect.get(window, "__speechTestCalls"))).toEqual([
    "speak:local:Session ready.",
    "pause",
    "resume",
    "cancel",
  ]);
  expect(promptRequests).toEqual([]);
});
