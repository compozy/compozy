import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** The pill that floats up while there is something to save, and is gone when there isn't. */
import { Button, cn } from "@compozy/ui";

export function UnsavedDock({
  count,
  blocked,
  saving = false,
  onDiscard,
  onSave,
}: {
  count: number;
  /** Why Save can't run yet, in place of the count. */
  blocked?: string;
  saving?: boolean;
  onDiscard: () => void;
  onSave: () => void;
}) {
  const locale = useLocale();

  if (count === 0) return null;
  return (
    <div className="pointer-events-none sticky bottom-5 z-10 flex justify-center">
      <div
        className={cn(
          "pointer-events-auto flex max-w-full flex-wrap items-center justify-end gap-x-3 gap-y-1.5 rounded-lg bg-card py-1.5 pe-1.5 ps-3 shadow-overlay",
          "app-motion-safe:animate-in fade-in slide-in-from-bottom-2 duration-base"
        )}
        role="status"
      >
        <span
          className={cn(
            "min-w-0 wrap-anywhere text-small-body",
            blocked ? "text-destructive" : "text-fg-2"
          )}
        >
          {blocked ??
            (count === 1 ? m.agent_editors_unsaved_count_one : m.agent_editors_unsaved_count_many)(
              { count: count.toLocaleString(locale) },
              { locale }
            )}
        </span>
        <div className="flex items-center gap-1">
          <Button disabled={saving} onClick={onDiscard} size="sm" type="button" variant="ghost">
            {m.agent_editors_discard({}, { locale })}
          </Button>
          <Button disabled={Boolean(blocked) || saving} onClick={onSave} size="sm" type="button">
            {m.agent_editors_save({}, { locale })}
          </Button>
        </div>
      </div>
    </div>
  );
}
