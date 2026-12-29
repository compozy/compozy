// The format of `agent-heads.generated.json`. The app and the generator use the same rules.
import type { HeadMood } from "../../../../packages/ui/src/agent-looks/contract";

/** The order of the moods in the generated file. */
export const HEAD_MOODS = [
  "awake",
  "working",
  "asks",
  "problem",
  "asleep",
] as const satisfies readonly HeadMood[];

/**
 * What `mobile/scripts/generate-agent-heads.ts` writes. All heads share the forms and the paints, and a
 * drawing is a list of tokens in base 36, with spaces between them:
 * - `form.paint`: one closed element. `.paint` starts a group, and `/` ends it.
 * - `~form`: a clip with that form. Its ID is `c` and the token of the form.
 *
 * A head has one drawing for each mood, with `|` between them. The first one is complete. Each
 * other one is `start,end,tokens`: the number of tokens that it has in common with the first one
 * at the start and at the end, and its own tokens between them.
 */
export interface HeadArt {
  /** The line of skin and hair (`$p`): `mix.share` of the outline in `mix.with`, by OKLab. */
  mix: { share: number; with: string };
  /** An element with the attributes that give its form. */
  forms: string[];
  /** The other attributes. `$b`, `$l`, `$d`, `$i` and `$p` are the colors of the agent. */
  paints: string[];
  heads: Record<string, { color: string; normal: string; small: string }>;
}

/** The tokens of one mood. */
function moodTokens(drawings: string, mood: HeadMood): string[] {
  const moods = drawings.split("|");
  const first = moods[0]!.split(" ");
  const index = HEAD_MOODS.indexOf(mood);
  if (index === 0) return first;
  const [start = "", end = "", own = ""] = moods[index]!.split(",");
  return [
    ...first.slice(0, Number(start)),
    ...own.split(" ").filter(Boolean),
    ...first.slice(first.length - Number(end)),
  ];
}

/** The SVG text of one drawing. The colors of the agent are still `$b`, `$l`, `$d`, `$i`, `$p`. */
export function headMarkup(
  { forms, paints }: Pick<HeadArt, "forms" | "paints">,
  drawings: string,
  mood: HeadMood
): string {
  const form = (token: string) => forms[parseInt(token, 36)]!;
  return moodTokens(drawings, mood)
    .map(token => {
      if (token === "/") return "</g>";
      if (token.startsWith("~")) {
        const id = token.slice(1);
        return `<clipPath id='c${id}'><${form(id)}/></clipPath>`;
      }
      const [shape, paint = ""] = token.split(".");
      const attributes = paints[parseInt(paint, 36)]!;
      return shape ? `<${form(shape)}${attributes}/>` : `<g${attributes}>`;
    })
    .join("");
}
