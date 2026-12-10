/**
 * `banner` block renderer (`_dx.md` §Block catalog (v1)).
 * Flat row directly on the canvas (no tinted fill): tone glyph, wrapping text,
 * trailing action(s), and a bottom hairline.
 */
import { AlertCircle, Info } from "@compozy/ui/icons";

import { StateGlyph } from "@compozy/ui";

import { ActionButton } from "./action-block";
import type { CatalogAction, CatalogBannerTone } from "./catalog-types";

export interface BannerBlockProps {
  tone: CatalogBannerTone;
  text: string;
  actions: readonly CatalogAction[];
  onRunAction?: (action: CatalogAction) => void;
}

export function BannerBlock({ tone, text, actions, onRunAction }: BannerBlockProps) {
  return (
    <div
      className="flex items-start gap-2 border-b border-line py-1.5 text-small-body text-fg"
      data-slot="catalog-banner-block"
      data-tone={tone}
      role={tone === "danger" ? "alert" : "status"}
    >
      <span className="mt-0.5 shrink-0">
        {tone === "danger" ? (
          <AlertCircle aria-hidden="true" className="size-3.5 text-destructive" />
        ) : tone === "attention" ? (
          <StateGlyph size="sm" state="attention" still />
        ) : (
          <Info aria-hidden="true" className="size-3.5 text-subtle" />
        )}
      </span>
      <p className="m-0 min-w-0 flex-1 leading-snug text-fg">{text}</p>
      {actions.length > 0 ? (
        <div className="flex shrink-0 items-center gap-1.5">
          {actions.map(action => (
            <ActionButton action={action} key={action.id} onRun={onRunAction} size="xs" />
          ))}
        </div>
      ) : null}
    </div>
  );
}
