import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Locator, Page } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import { sessionWindowSelectors } from "../fixtures/selectors";
import type { BrowserRuntime } from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

const fixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_transcript_whitespace_fixture.json"
);
const agentName = "transcript-whitespace-agent";

test.use({
  runtimeOptions: {
    seed: { mockAgents: [{ fixturePath: fixture, fixtureAgent: agentName }] },
  },
});

async function openMockSession(appPage: Page, runtime: BrowserRuntime) {
  if (!runtime.paths) throw new Error("transcript E2E requires an isolated runtime");
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  await completeOnboardingIfPrompted(appPage);
  const created = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
  });
  const sessionId = created.session.id;
  await appPage.goto(runtime.url(`/agents/${agentName}/sessions/${sessionId}`));
  const window = sessionWindow(appPage, sessionId);
  return { window, ui: sessionWindowSelectors(window, appPage) };
}

test("split Mermaid and Markdown chunks render as separate elements after reload", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const { window, ui } = await openMockSession(appPage, runtime);
  // Invariant: authored soft breaks, lists, links, and inline code keep their visual structure through
  // send/reload, typed the way an operator types them (#872, #967).
  // Owner: session transcript browser rendering; canonical suite: this file.
  const url = "https://example.com/docs/transcript";
  const pastedList =
    "- first item\n- second item\n  - nested item\n\nRun `printf 'a  b'` then `printf 'a b'`.";
  // The fixture answers only this exact text, so the reply proves the wire kept every break.
  await ui.composerTextarea.click();
  await ui.composerTextarea.pressSequentially("show the diagram");
  await ui.composerTextarea.press("Shift+Enter");
  // Typed one character at a time, the URL first matches as a short prefix.
  await ui.composerTextarea.pressSequentially(`on a separate line, see ${url}`);
  await expect(
    window.getByTestId("composer-input").locator('span[style*="--compozy-composer-link"]')
  ).toHaveText([url]);
  await ui.composerTextarea.press("Shift+Enter");
  await ui.composerTextarea.press("Shift+Enter");
  await ui.composerTextarea.evaluate((element, text) => {
    const clipboardData = new DataTransfer();
    clipboardData.setData("text/plain", text);
    element.dispatchEvent(
      new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true })
    );
  }, pastedList);
  await expect(ui.composerTextarea).toContainText("nested item");
  await ui.composerTextarea.press("Enter");

  const bubble = window.getByTestId("user-message-bubble");
  const assertAuthoredLayout = async () => {
    await expect(bubble.getByRole("listitem")).toHaveText([
      "first item",
      /^second item\s+nested item\s*$/,
      "nested item",
    ]);
    await expect(bubble.getByRole("link", { name: url })).toHaveAttribute("target", "_blank");
    const inlineCode = bubble.locator("p code");
    await expect(inlineCode).toHaveText(["printf 'a  b'", "printf 'a b'"]);
    await expect
      .poll(() =>
        inlineCode.evaluateAll(elements => {
          const [doubleSpace, singleSpace] = elements;
          if (!doubleSpace || !singleSpace) return 0;
          return (
            doubleSpace.getBoundingClientRect().width - singleSpace.getBoundingClientRect().width
          );
        })
      )
      .toBeGreaterThan(1);
    // Markdown's whitespace between blocks never renders as blank lines inside the bubble.
    await expect
      .poll(() => bubble.evaluate(element => (element as HTMLElement).innerText))
      .not.toMatch(/\n{3,}/);
    await expect
      .poll(() =>
        bubble
          .locator("p")
          .first()
          .evaluate(element => {
            const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
            const lines: Text[] = [];
            for (let node = walker.nextNode(); node; node = walker.nextNode()) {
              lines.push(node as Text);
            }
            const first = lines.find(node => node.data.includes("show the diagram"));
            const next = lines.find(node => node.data.includes("on a separate line"));
            if (!first || !next) return false;
            const top = (node: Text) => {
              const range = document.createRange();
              range.setStart(node, 0);
              range.setEnd(node, 1);
              return range.getBoundingClientRect().top;
            };
            return top(next) > top(first);
          })
      )
      .toBe(true);
    await appPage.mouse.move(0, 0);
    await expect(window.getByTestId("user-message-actions")).toHaveCSS("opacity", "1");
    await expect(window.getByTestId("assistant-message-actions")).toHaveCSS("opacity", "1");
  };
  const markdown = window.getByTestId("message-markdown");
  await expect(markdown.getByRole("heading", { name: "After the diagram" })).toBeVisible();
  await expect(markdown.getByText("The paragraph is outside the code block.")).toBeVisible();
  await expect(markdown.getByRole("img", { name: "Mermaid diagram" })).toBeVisible();
  await markdown.getByRole("button", { name: "View source", exact: true }).click();
  await expect
    .poll(() => markdown.locator('[data-slot="code-block-line"]').allTextContents())
    .toEqual(expect.arrayContaining(["flowchart LR", "A --> B"]));
  await expect(markdown.locator("pre")).not.toContainText("After the diagram");

  await assertAuthoredLayout();
  // Invariant: the mouse wheel over an inline diagram scrolls the transcript instead of being
  // swallowed by the diagram frame (#1164). Real Chromium owns wheel chaining; jsdom has none.
  const transcript = window.getByTestId("chat-view");
  await expect
    .poll(() => transcript.evaluate(element => element.scrollHeight - element.clientHeight))
    .toBeGreaterThan(0);
  const diagram = markdown.getByRole("img", { name: "Mermaid diagram" });
  await diagram.hover();
  const scrollBeforeWheel = await transcript.evaluate(element => element.scrollTop);
  await appPage.mouse.wheel(0, scrollBeforeWheel > 0 ? -200 : 200);
  await expect
    .poll(() => transcript.evaluate(element => element.scrollTop))
    .not.toBe(scrollBeforeWheel);
  await browserArtifacts.captureScreenshot("authored-message-layout", appPage);
  await appPage.reload();
  await expect(markdown.getByRole("heading", { name: "After the diagram" })).toBeVisible();
  await expect(markdown.getByText("The paragraph is outside the code block.")).toBeVisible();
  await expect(markdown.getByRole("img", { name: "Mermaid diagram" })).toBeVisible();
  await markdown.getByRole("button", { name: "View source", exact: true }).click();
  await expect
    .poll(() => markdown.locator('[data-slot="code-block-line"]').allTextContents())
    .toEqual(expect.arrayContaining(["flowchart LR", "A --> B"]));
  await expect(markdown.locator("pre")).not.toContainText("After the diagram");
  await assertAuthoredLayout();
});

// Invariant: a diagram from an agent never makes the browser contact another host, by an image, a
// style or label markup, and it does not stop the diagrams after it. Real Chromium owns the requests.
test("diagrams with remote addresses send no request", async ({ appPage, runtime }) => {
  const remoteRequests: string[] = [];
  appPage.on("request", request => {
    if (new URL(request.url()).hostname === "remote.invalid") remoteRequests.push(request.url());
  });
  const { window, ui } = await openMockSession(appPage, runtime);
  await ui.composerTextarea.click();
  await ui.composerTextarea.pressSequentially("draw the remote diagrams");
  await ui.composerTextarea.press("Enter");

  const markdown = window.getByTestId("message-markdown");
  await expect(markdown.getByText("The diagrams end here.")).toBeVisible();
  const diagrams = markdown.locator('[data-slot="markdown-mermaid"]');
  await expect(diagrams).toHaveCount(4);
  const picture = (index: number) =>
    diagrams.nth(index).getByRole("img", { name: "Mermaid diagram" });
  // A transcript that follows its end returns there after each scroll without a reader gesture
  // (ADR-007). The mouse wheel gives the position to the reader, so the next scroll stays. A
  // blocked diagram draws as a shorter source block, and the transcript can shrink under the
  // reader to its end. Each attempt takes the position again before it scrolls to the diagram.
  const transcript = window.getByTestId("chat-view");
  // A diagram draws only near the screen.
  const reveal = (index: number, result: Locator) =>
    expect(async () => {
      await transcript.hover();
      await appPage.mouse.wheel(0, -200);
      await diagrams.nth(index).scrollIntoViewIfNeeded();
      await expect(result).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 20_000 });
  for (const index of [0, 1]) {
    const source = diagrams.nth(index).locator("code");
    await reveal(index, source);
    await expect(source).toContainText("remote.invalid");
  }
  // The label keeps its text and loses the image, so this diagram and the safe one are drawn.
  for (const index of [2, 3]) await reveal(index, picture(index));
  await expect(picture(0)).toHaveCount(0);
  await expect(picture(1)).toHaveCount(0);
  expect(remoteRequests).toEqual([]);
});
