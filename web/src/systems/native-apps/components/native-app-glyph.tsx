import { AppWindow } from "@compozy/ui/icons";

/** The place of an app icon. The daemon sends no icons, so each app has the same one. */
export function NativeAppGlyph({ muted = false }: { muted?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={`flex size-7 shrink-0 items-center justify-center rounded-md bg-fg/7 text-fg-2 ${muted ? "opacity-50" : ""}`}
    >
      <AppWindow className="size-4" />
    </span>
  );
}
