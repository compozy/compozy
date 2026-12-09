/**
 * The `openui` fence host of one `StreamMarkdown` document and the fences found in its text.
 * Fenced code renderers receive only their code, so they find their fence index here.
 */
import { createContext } from "react";

import { scanOpenUIFences, type ScannedOpenUIFence } from "./component-block/openui/fences";
import type { OpenUIFenceHost } from "./component-block/openui/types";

export interface StreamMarkdownOpenUI {
  host: OpenUIFenceHost;
  fences: readonly ScannedOpenUIFence[];
}

export const StreamMarkdownOpenUIContext = createContext<StreamMarkdownOpenUI | null>(null);

export function streamMarkdownOpenUI(
  host: OpenUIFenceHost | undefined,
  markdown: string
): StreamMarkdownOpenUI | null {
  return host ? { host, fences: scanOpenUIFences(markdown) } : null;
}
