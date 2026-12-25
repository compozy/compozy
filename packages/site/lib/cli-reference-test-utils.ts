import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { contentRoot } from "./content-test-utils";

interface CliCommand {
  /** Each documented flag, and whether the flag takes a value. */
  flags: ReadonlyMap<string, boolean>;
  takesArguments: boolean;
}

const cliReferenceRoot = resolve(contentRoot, "docs/cli");

/** Each command of the generated CLI reference, from its usage line and its option tables. */
const commands = new Map<string, CliCommand>();
for (const file of readdirSync(cliReferenceRoot, { encoding: "utf8", recursive: true })) {
  if (!file.endsWith(".mdx")) continue;
  const page = readFileSync(resolve(cliReferenceRoot, file), "utf8");
  const name = /^## (compozy.*)$/m.exec(page)?.[1]?.trim();
  if (!name) continue;
  const flags = new Map<string, boolean>();
  const options = page.slice(page.indexOf("### Options"));
  for (const [, short, long, type] of options.matchAll(
    /^ {2,}(?:(-\w), )?(--[a-z][\w-]*)( \w+\b(?!\[=))?/gm
  )) {
    flags.set(long, Boolean(type));
    if (short) flags.set(short, Boolean(type));
  }
  const usage = page.split("\n").find(line => line.startsWith(`${name} `)) ?? name;
  commands.set(name, {
    flags,
    takesArguments: /[<[](?!flags\]|command\])/.test(usage.slice(name.length)),
  });
}

/** What the CLI reference does not document in a command: a subcommand, an argument or a flag. */
export function undocumentedCommand(words: readonly string[]): string | undefined {
  let name = "compozy";
  let hasArgument = false;
  for (let index = 1; index < words.length; index += 1) {
    const word = words[index];
    if (word === "--") break;
    const flag = /^-(?:-[a-z][\w-]*|[a-z])(?==|$)/i.exec(word)?.[0];
    if (flag) {
      // An extension declares the flags of its own commands.
      if (name === "compozy extension exec") continue;
      const takesValue = commands.get(name)?.flags.get(flag);
      if (takesValue === undefined) return `${name} ${flag}`;
      if (takesValue && word === flag) index += 1;
      continue;
    }
    if (hasArgument) continue;
    // `enable/disable` and `jobs|triggers` name one subcommand each.
    const names = word.split(/[/|]/).map(part => `${name} ${part}`);
    if (names.every(candidate => commands.has(candidate))) {
      name = names[0];
      continue;
    }
    if (!commands.get(name)?.takesArguments && /^[a-z]/i.test(word)) return `${name} ${word}`;
    hasArgument = true;
  }
  return undefined;
}

/** The `compozy` commands of a shell text, as words. A quoted value or a placeholder becomes `_`. */
export function cliInvocations(shell: string): string[][] {
  return shell
    .replaceAll("\\\n", " ")
    .replaceAll("\\|", "|")
    .replaceAll(/^\s*#.*$/gm, "")
    .replaceAll(/"?\$\(|\)"/g, "\n")
    .replaceAll(/"[^"\n]*"|'[^'\n]*'|<[^<>\n]*>/g, "_")
    .replaceAll(/\[[^\]\n]*\]/g, option => option.replaceAll(" | ", " "))
    .split(/\n|&&|;|\s\|\|?\s/)
    .flatMap(segment => {
      const words = segment
        .split(/\s+/)
        .map(word => word.replace(/^[[({]+|(?<=\w)[\])},.:]+$/g, ""))
        .filter(word => word !== "" && word !== "..." && word !== "…");
      // `-u compozy` names a system user or a service, not the command.
      const start = words.findIndex(
        (word, index) => word === "compozy" && !words[index - 1]?.startsWith("-")
      );
      return start < 0 ? [] : [words.slice(start)];
    });
}
