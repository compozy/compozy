import { createFileTreeIconResolver, getBuiltInSpriteSheet } from "@pierre/trees";
import type * as React from "react";

import { cn } from "../../lib/utils";
import { FILE_ICON_SET } from "./file-tree-model";

type FileTypeHue =
  | "blue"
  | "cyan"
  | "green"
  | "indigo"
  | "mauve"
  | "orange"
  | "pink"
  | "purple"
  | "red"
  | "teal"
  | "vermilion"
  | "yellow";

/** Pierre gives these hues inside the tree's shadow root alone; a type not listed is grey. */
const TYPE_HUES: Readonly<Record<string, FileTypeHue>> = {
  astro: "purple",
  babel: "yellow",
  bash: "green",
  biome: "blue",
  bootstrap: "indigo",
  browserslist: "yellow",
  bun: "mauve",
  c: "blue",
  claude: "orange",
  cpp: "blue",
  css: "indigo",
  database: "purple",
  docker: "blue",
  eslint: "indigo",
  git: "vermilion",
  go: "cyan",
  graphql: "pink",
  html: "orange",
  image: "pink",
  javascript: "yellow",
  json: "orange",
  markdown: "green",
  mcp: "teal",
  npm: "red",
  oxc: "cyan",
  postcss: "red",
  prettier: "teal",
  python: "blue",
  react: "cyan",
  ruby: "red",
  rust: "orange",
  sass: "pink",
  svelte: "red",
  svg: "orange",
  svgo: "green",
  swift: "orange",
  table: "teal",
  tailwind: "cyan",
  terraform: "indigo",
  typescript: "blue",
  vite: "purple",
  vscode: "blue",
  vue: "green",
  wasm: "indigo",
  webpack: "blue",
  yml: "red",
  zig: "orange",
  zip: "orange",
};

const resolver = createFileTreeIconResolver({ set: FILE_ICON_SET, colored: true });
const masks = new Map<string, string>();

/** One symbol of the sprite as a mask. The glyphs use one ink, so the mask carries all of them. */
function glyphMask(name: string): string {
  const known = masks.get(name);
  if (known !== undefined) return known;
  const sprite = getBuiltInSpriteSheet(FILE_ICON_SET);
  const symbol = new RegExp(`<symbol id="${name}" viewBox="([^"]+)"[^>]*>([\\s\\S]*?)</symbol>`);
  const [, viewBox = "0 0 16 16", body = ""] = sprite.match(symbol) ?? [];
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${viewBox}">${body}</svg>`;
  const mask = `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
  masks.set(name, mask);
  return mask;
}

export interface FileTypeIconProps extends Omit<React.ComponentProps<"span">, "children"> {
  /** A file name or path; the type comes from its name and extension. */
  path: string;
}

/**
 * The icon the file tree gives a file, for the places that name a file outside the tree. It is
 * decorative: the name beside it says what the file is. The default size is the tree's.
 */
export function FileTypeIcon({ path, className, style, ...props }: FileTypeIconProps) {
  const { name, token = "default" } = resolver.resolveIcon("file-tree-icon-file", path);
  return (
    <span
      aria-hidden="true"
      data-slot="file-type-icon"
      data-file-type={token}
      className={cn(
        "inline-block size-4 shrink-0 bg-current mask-contain mask-center mask-no-repeat forced-color-adjust-none",
        className
      )}
      style={{
        color: `var(--file-type-${TYPE_HUES[token] ?? "gray"})`,
        maskImage: glyphMask(name),
        ...style,
      }}
      {...props}
    />
  );
}
