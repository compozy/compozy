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
          {blocked ?? `${count} unsaved ${count === 1 ? "change" : "changes"}`}
        </span>
        <div className="flex items-center gap-1">
          <Button disabled={saving} onClick={onDiscard} size="sm" type="button" variant="ghost">
            Discard
          </Button>
          <Button disabled={Boolean(blocked) || saving} onClick={onSave} size="sm" type="button">
            Save
          </Button>
        </div>
      </div>
    </div>
  );
}
