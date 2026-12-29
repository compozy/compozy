// Draws every head in every mood and packs the result. `HeadArt` describes the format.

import { createRequire } from "node:module";

import type { ReactElement } from "react";

import type {
  CharacterDefinition,
  CharacterDrawingProps,
} from "../../../packages/ui/src/agent-looks/contract";
import { HEAD_MOODS, type HeadArt } from "../../src/components/ui/agent-head-format";
import { headTags, type HeadTag } from "./head-markup";

// The drawings use the React of packages/ui, and a hook works only with that same copy.
const require = createRequire(new URL("../../../packages/ui/package.json", import.meta.url));
const { createElement } = require("react") as typeof import("react");
const { renderToStaticMarkup } = require("react-dom/server") as {
  renderToStaticMarkup(element: ReactElement): string;
};

const TONES = { base: "$b", light: "$l", dark: "$d", ink: "$i" };

/** The line of skin and hair, `peopleOn` in the library. */
const MIX = /color-mix\(in oklab, \$i (\d+)%, (#[0-9a-f]{6})\)/g;

/** Gives each different string a number, in the order of its first use. */
class Pool {
  private readonly numbers = new Map<string, number>();

  token(text: string): string {
    const number = this.numbers.get(text) ?? this.numbers.size;
    this.numbers.set(text, number);
    return number.toString(36);
  }

  list(): string[] {
    return [...this.numbers.keys()];
  }
}

/** `start,end,tokens` against the first mood. */
function difference(first: readonly string[], tokens: readonly string[]): string {
  const most = Math.min(first.length, tokens.length);
  let start = 0;
  while (start < most && first[start] === tokens[start]) start += 1;
  let end = 0;
  while (end < most - start && first.at(-1 - end) === tokens.at(-1 - end)) end += 1;
  return [start, end, tokens.slice(start, tokens.length - end).join(" ")].join(",");
}

export function buildHeads(characters: readonly CharacterDefinition[]): HeadArt {
  const forms = new Pool();
  const paints = new Pool();
  const mixes = new Map<string, HeadArt["mix"]>();

  const token = (tag: HeadTag): string => {
    switch (tag.kind) {
      case "element":
        return `${forms.token(tag.form)}.${paints.token(tag.paint)}`;
      case "group":
        return `.${paints.token(tag.paint)}`;
      case "clip":
        return `~${forms.token(tag.form)}`;
      case "end":
        return "/";
    }
  };

  const draw = (Drawing: CharacterDefinition["Drawing"], small: boolean): string => {
    const moods = HEAD_MOODS.map(mood => {
      const props: CharacterDrawingProps = { mood, small, tones: TONES };
      const markup = renderToStaticMarkup(createElement("svg", null, createElement(Drawing, props)))
        .slice("<svg>".length, -"</svg>".length)
        .replace(MIX, (text, share: string, color: string) => {
          mixes.set(text, { share: Number(share) / 100, with: color });
          return "$p";
        });
      return headTags(markup, form => `c${forms.token(form)}`).map(token);
    });
    const [first = [], ...others] = moods;
    return [first.join(" "), ...others.map(tokens => difference(first, tokens))].join("|");
  };

  const heads: HeadArt["heads"] = {};
  for (const { id, color, Drawing } of characters) {
    if (Object.hasOwn(heads, id)) throw new Error(`Two characters have the ID ${id}.`);
    heads[id] = { color, normal: draw(Drawing, false), small: draw(Drawing, true) };
  }
  const [mix, ...otherMixes] = mixes.values();
  if (!mix || otherMixes.length > 0)
    throw new Error("The phone can mix only one line color for skin and hair.");
  return { mix, forms: forms.list(), paints: paints.list(), heads };
}
