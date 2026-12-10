/**
 * `empty` block renderer (`_dx.md` §Block catalog (v1)).
 * Composes `@compozy/ui` `Empty` in its compact framed layout with optional hint and action.
 */
import { Inbox } from "@compozy/ui/icons";

import { Empty } from "@compozy/ui";

import { ActionButton } from "./action-block";
import type { CatalogAction } from "./catalog-types";

export interface EmptyBlockProps {
  text: string;
  hint?: string;
  action?: CatalogAction;
  onRunAction?: (action: CatalogAction) => void;
}

export function EmptyBlock({ text, hint, action, onRunAction }: EmptyBlockProps) {
  return (
    <div data-slot="catalog-empty-block">
      <Empty
        action={action ? <ActionButton action={action} onRun={onRunAction} size="xs" /> : undefined}
        className="min-h-0 flex-row items-center justify-start gap-2.5 px-3 py-2 text-left [&_[data-slot=empty-action]]:mt-0 [&_[data-slot=empty-action]]:shrink-0 [&_[data-slot=empty-icon]]:shrink-0 [&_[data-slot=empty-title]]:min-w-0 [&_[data-slot=empty-title]]:flex-1"
        framed
        icon={Inbox}
        size="compact"
        title={
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="truncate text-meta font-medium text-fg">{text}</span>
            {hint ? (
              <span className="text-micro font-normal leading-snug text-muted-foreground">
                {hint}
              </span>
            ) : null}
          </span>
        }
      />
    </div>
  );
}
