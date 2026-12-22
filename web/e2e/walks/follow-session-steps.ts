import { mkdtempSync, writeFileSync } from "node:fs";
import { writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

// Only an agent process makes tool steps in a transcript, and its fixture has fixed arguments.
// Thus the walk opens a page first, then writes its tab id into the fixture of the next agent.
const fixturePath = path.join(
  mkdtempSync(path.join(os.tmpdir(), "compozy-browser-steps-")),
  "steps.json"
);

export const readerAgent = "browser-step-reader";
export const readPagesText = "read the pages";
export const readPagesDone = "I read the pages.";

interface StepPages {
  /** An open page of the session Browser that the agent reads and captures. */
  tabId: string;
  /** The address of the page that the agent opens. */
  url: string;
  /** The address of the private page that the agent opens. */
  privateUrl: string;
}

function readerFixture({ tabId, url, privateUrl }: StepPages): string {
  const calls = [
    ["open", { url, reveal: false }],
    ["snapshot", { tab_id: tabId }],
    ["save_screenshot", { tab_id: tabId }],
    ["open", { url: privateUrl, ephemeral: true, reveal: false }],
  ] as const;
  return JSON.stringify({
    version: 2,
    agents: [
      {
        name: readerAgent,
        provider: "acpmock",
        permissions: "approve-all",
        prompt: "You read pages in the Browser.",
        turns: [
          {
            name: "read-pages",
            match: { turn_source: "user", user_text: readPagesText },
            steps: [
              ...calls.map(([tool, input], index) => ({
                kind: "native_tool_call",
                tool_id: `compozy__browser_${tool}`,
                tool_call_id: `read-pages-${index}`,
                raw_input: input,
              })),
              { kind: "assistant", text: readPagesDone },
              // The agent keeps its turn, so the steps stay in one group that the walk opens.
              { kind: "driver_control", driver_control: { action: "block_until_cancel" } },
            ],
          },
        ],
      },
    ],
  });
}

// The runtime reads the fixture when it starts, so a complete one must be there.
writeFileSync(
  fixturePath,
  readerFixture({ tabId: "brw_none", url: "about:blank", privateUrl: "about:blank" })
);

export const readerMockAgent = { fixturePath, fixtureAgent: readerAgent };

/** Sets the pages of the reader. Its next session uses them. */
export const setReaderPages = (pages: StepPages): Promise<void> =>
  writeFile(fixturePath, readerFixture(pages));
