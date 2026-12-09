/**
 * The `openui` fence host of one `StreamMarkdown` document and the fences found in its text.
 * Fenced code renderers receive only their code and their block-relative position, so they find
 * their fence index here.
 */
import { createContext } from "react";
import { parseMarkdownIntoBlocks } from "streamdown";

import {
  blockFenceStarts,
  scanOpenUIFences,
  type ScannedOpenUIFence,
} from "./component-block/openui/fences";
import type { OpenUIFenceHost } from "./component-block/openui/types";

/**
 * The blocks Streamdown renders for one document. Streamdown parses each block on its own, so a
 * code node's position is relative to its block. `fences[i]` holds the `openui` fences of block
 * `i`, and `starts[i]` counts the fences of the blocks before it.
 */
export interface StreamMarkdownOpenUIBlocks {
  fences: readonly (readonly ScannedOpenUIFence[])[];
  starts: readonly number[];
}

/**
 * A block split for one `StreamMarkdown` instance. Streamdown calls `parse` with its own input
 * before it renders the blocks, so `current` always describes the blocks on screen. `parse` keeps
 * one identity per instance: Streamdown memoizes on it.
 */
export interface StreamMarkdownOpenUIBlockSplit {
  current: StreamMarkdownOpenUIBlocks | null;
  parse: (markdown: string) => string[];
}

export function createOpenUIBlockSplit(): StreamMarkdownOpenUIBlockSplit {
  const split: StreamMarkdownOpenUIBlockSplit = {
    current: null,
    parse: markdown => {
      const blocks = parseMarkdownIntoBlocks(markdown);
      const fences = blocks.map(block => scanOpenUIFences(block));
      split.current = { fences, starts: blockFenceStarts(fences) };
      return blocks;
    },
  };
  return split;
}

export interface StreamMarkdownOpenUI {
  host: OpenUIFenceHost;
  fences: readonly ScannedOpenUIFence[];
  blocks: StreamMarkdownOpenUIBlockSplit;
}

export const StreamMarkdownOpenUIContext = createContext<StreamMarkdownOpenUI | null>(null);

/** The index of the Streamdown block that renders the current subtree. */
export const StreamMarkdownBlockIndexContext = createContext<number | null>(null);

export function streamMarkdownOpenUI(
  host: OpenUIFenceHost | undefined,
  markdown: string,
  blocks: StreamMarkdownOpenUIBlockSplit
): StreamMarkdownOpenUI | null {
  return host ? { host, fences: scanOpenUIFences(markdown), blocks } : null;
}
