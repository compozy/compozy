import type { SessionSummary } from "@/data/sessions";

export type SlashCommand = Pick<
  SessionSummary["available_commands"][number],
  "name" | "description"
>;

const bareName = (name: string) => name.replace(/^\//, "");

/** The text after "/" while the message is only the start of a command. Null closes the menu. */
export function slashQuery(text: string): string | null {
  return /^\/(\S*)$/.exec(text)?.[1] ?? null;
}

/** 0 for a name that starts with the query, 1 for a name with it, 2 for a description with it. */
function rank({ name, description }: SlashCommand, query: string): number | null {
  const bare = bareName(name).toLowerCase();
  if (bare.startsWith(query)) return 0;
  if (bare.includes(query)) return 1;
  return description.toLowerCase().includes(query) ? 2 : null;
}

/** The commands that match, best first (web parity: `session-command-menu-model.ts`). */
export function matchCommands(
  commands: readonly SlashCommand[],
  text: string
): readonly SlashCommand[] {
  const query = slashQuery(text)?.toLowerCase();
  if (query === undefined) return [];
  return commands
    .flatMap(command => {
      const order = rank(command, query);
      return order === null ? [] : [{ command, order }];
    })
    .sort((a, b) => a.order - b.order)
    .map(({ command }) => command);
}

/** The commands of the open menu. A complete name leaves nothing to choose. */
export function openCommands(
  commands: readonly SlashCommand[],
  text: string
): readonly SlashCommand[] {
  const matches = matchCommands(commands, text);
  const [only] = matches;
  return matches.length === 1 && only && commandToken(only) === text ? [] : matches;
}

/** The exact token that the agent reads. */
export function commandToken({ name }: Pick<SlashCommand, "name">): string {
  return `/${bareName(name)}`;
}
