import { describe, expect, it } from "vitest";

import { installSteps } from "@/components/landing/content";
import { bundledExtensions } from "../marketplace-bundled";
import {
  ADD_SOURCE_COMMAND,
  extensionEntries,
  installCommand,
  marketplaceSearchCommand,
} from "../marketplace-catalog";
import { cliInvocations, undocumentedCommand } from "../cli-reference-test-utils";
import { FIRST_RUN_COMMANDS } from "../release/install-commands";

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

/** What the CLI reference does not document in `line`: a subcommand, an argument or a flag. */
function undocumented(line: string): string[] {
  return cliInvocations(line).flatMap(words => undocumentedCommand(words) ?? []);
}

describe("CLI snippets outside the documentation pages", () => {
  it.each(SURFACES)("shows only documented commands and flags in the %s", (_surface, commands) => {
    expect(commands.length).toBeGreaterThan(0);
    expect(commands.filter(command => !command.startsWith("compozy "))).toEqual([]);
    expect(commands.flatMap(undocumented)).toEqual([]);
  });

  it("opens the first session with one command on the landing and on the docs home", () => {
    expect(FIRST_RUN_COMMANDS.at(-1)).toBe(installSteps("en").at(-1)?.command);
  });

  it("reports a removed subcommand and an unknown flag", () => {
    expect(undocumented("compozy gateway status")).toEqual(["compozy gateway"]);
    expect(undocumented("compozy session new --folder-name docs")).toEqual([
      "compozy session new --folder-name",
    ]);
  });
});
