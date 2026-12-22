import { mkdir, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { stripVTControlCharacters } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { test as base } from "../fixtures/test";

export { expect } from "../fixtures/test";

const outputRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../.tmp/playwright/walks"
);

interface Observation {
  step: string;
  expected: string;
  result: "pass" | "fail";
  milliseconds: number;
  image?: string;
  error?: string;
}

export interface Walk {
  /**
   * One observation of a scenario: one assertion and one image of the screen after it. A failed
   * observation does not stop the walk. An action outside an observation does stop it.
   */
  observe(
    step: string,
    expected: string,
    screen: Page | Locator,
    check: () => Promise<void>
  ): Promise<boolean>;
}

const slug = (text: string) =>
  text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "")
    .slice(0, 60);
const plain = (error: unknown) =>
  stripVTControlCharacters(error instanceof Error ? error.message : String(error));

export const test = base.extend<{ walk: Walk }>({
  walk: async ({ browserName: _browserName }, provide, testInfo) => {
    const scenario = path.basename(testInfo.file, ".walk.ts");
    const directory = path.join(outputRoot, scenario);
    const part = slug(testInfo.title);
    const observations: Observation[] = [];
    await mkdir(directory, { recursive: true });
    await provide({
      observe: async (step, expected, screen, check) => {
        const started = Date.now();
        const observation: Observation = { step, expected, result: "pass", milliseconds: 0 };
        try {
          await check();
        } catch (error) {
          observation.result = "fail";
          observation.error = plain(error);
        }
        observation.milliseconds = Date.now() - started;
        const number = String(observations.push(observation)).padStart(2, "0");
        const image = `${part}-${number}-${slug(step)}.png`;
        try {
          await screen.screenshot({ path: path.join(directory, image), timeout: 10_000 });
          observation.image = image;
        } catch (error) {
          observation.result = "fail";
          observation.error = [observation.error, `No image: ${plain(error)}`]
            .filter(Boolean)
            .join("\n");
        }
        return observation.result === "pass";
      },
    });
    const failed = observations.filter(({ result }) => result === "fail");
    // A body that stopped early has its own error, so the report names the steps that did not run.
    const stopped =
      testInfo.errors
        .map(({ message, value }) => stripVTControlCharacters(message ?? value ?? ""))
        .join("\n") || undefined;
    await writeFile(
      path.join(directory, `${part}.json`),
      `${JSON.stringify({ scenario, part: testInfo.title, stopped, observations }, null, 2)}\n`
    );
    if (failed.length > 0) {
      throw new Error(
        failed.map(({ step, expected, error }) => `${step}: ${expected}\n${error}`).join("\n\n")
      );
    }
  },
});
