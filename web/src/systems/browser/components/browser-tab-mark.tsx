import { StateGlyph } from "@compozy/ui";
import type { BrowserTabMark } from "../lib/browser-tab-groups";

/** The mark of a tab. The control around it has the text, so the mark has no name of its own. */
export function BrowserTabMarkGlyph({ mark, label }: { mark: BrowserTabMark; label?: string }) {
  if (mark !== "unseen") return <StateGlyph size="sm" state={mark} label={label} />;
  return (
    <span
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : "true"}
      className="size-1.5 rounded-pill bg-fg"
    />
  );
}
