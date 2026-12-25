import type { CodeBlockResolvedTheme } from "./code-theme";

export interface MermaidImageKey {
  code: string;
  theme: CodeBlockResolvedTheme;
}

/** The image address of a drawn diagram, or `null` for a source that cannot be drawn. */
export type MermaidImage = string | null;

const MAX_ENTRIES = 32;
const MAX_BYTES = 8 * 1024 * 1024;

const entries = new Map<string, { bytes: number; image: MermaidImage }>();
let totalBytes = 0;

function cacheKey({ code, theme }: MermaidImageKey): string {
  return `${theme}:${code}`;
}

function removeEntry(id: string): void {
  const entry = entries.get(id);
  if (!entry) return;
  entries.delete(id);
  totalBytes -= entry.bytes;
}

/**
 * Settled diagrams, least recently written first, bounded by entries and by bytes. Its own module,
 * so a diagram that returns to a virtual window is on screen in the first frame, without the
 * renderer.
 */
export const mermaidImageCache = {
  /** `undefined` when the diagram did not settle yet. Has no side effect, so a render can call it. */
  read: (key: MermaidImageKey): MermaidImage | undefined => entries.get(cacheKey(key))?.image,
  write: (key: MermaidImageKey, image: MermaidImage): void => {
    const id = cacheKey(key);
    const bytes = (id.length + (image?.length ?? 0)) * 2;
    removeEntry(id);
    if (bytes > MAX_BYTES) return;
    entries.set(id, { bytes, image });
    totalBytes += bytes;
    for (const oldest of entries.keys()) {
      if (entries.size <= MAX_ENTRIES && totalBytes <= MAX_BYTES) break;
      removeEntry(oldest);
    }
  },
  remove: (key: MermaidImageKey): void => removeEntry(cacheKey(key)),
};
