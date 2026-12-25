import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

import { installSteps } from "@/components/landing/content";
import { bundledExtensions } from "../marketplace-bundled";
import {
  ADD_SOURCE_COMMAND,
  extensionEntries,
  installCommand,
  marketplaceSearchCommand,
} from "../marketplace-catalog";
import { contentRoot } from "../content-test-utils";
import { FIRST_RUN_COMMANDS } from "../release/install-commands";

const cliReferenceRoot = resolve(contentRoot, "docs/cli");

/** The surfaces outside the documentation pages that show a `compozy` command. */
const SURFACES: ReadonlyArray<readonly [string, readonly string[]]> = [
  ["landing install steps", installSteps("en").map(step => step.command)],
  ["docs home", FIRST_RUN_COMMANDS],
  ["marketplace sources", [ADD_SOURCE_COMMAND]],
  [
    "marketplace entries",
    extensionEntries.flatMap(entry => [marketplaceSearchCommand(entry), installCommand(entry)]),
  ],
  ["built-in extensions", bundledExtensions.map(extension => extension.statusCommand)],
];

/** Each command of the generated CLI reference, with the text of its page. */
const reference = new Map<string, string>();
for (const file of readdirSync(cliReferenceRoot, { encoding: "utf8", recursive: true })) {
  if (!file.endsWith(".mdx")) continue;
  const page = readFileSync(resolve(cliReferenceRoot, file), "utf8");
  const command = /^## (compozy(?: [^\n]+)?)$/m.exec(page)?.[1];
  if (command) reference.set(command.trim(), page);
}

/** What the CLI reference does not document in `line`: a subcommand or a flag. */
function undocumented(line: string): string | undefined {
  const words = line.split(/\s+/);
  let end = words.length;
  while (end > 0 && !reference.has(words.slice(0, end).join(" "))) end -= 1;
  const command = words.slice(0, end).join(" ");
  const page = reference.get(command);
  if (!page) return line;
  const next = words[end];
  const hasSubcommands = [...reference.keys()].some(name => name.startsWith(`${command} `));
  if (hasSubcommands && next && !next.startsWith("-")) return `${command} ${next}`;
  const flag = words.slice(end).find(word => word.startsWith("--") && !page.includes(`${word} `));
  return flag && `${command} ${flag}`;
}

describe("CLI snippets outside the documentation pages", () => {
  it.each(SURFACES)("shows only documented commands and flags in the %s", (_surface, commands) => {
    expect(commands.length).toBeGreaterThan(0);
    expect(commands.flatMap(command => undocumented(command) ?? [])).toEqual([]);
  });

  it("opens the first session with one command on the landing and on the docs home", () => {
    expect(FIRST_RUN_COMMANDS.at(-1)).toBe(installSteps("en").at(-1)?.command);
  });

  it("reports a removed subcommand and an unknown flag", () => {
    expect(undocumented("compozy gateway status")).toBe("compozy gateway");
    expect(undocumented("compozy session new --folder-name docs")).toBe(
      "compozy session new --folder-name"
    );
  });
});
