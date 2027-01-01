/** The icon of an app, in its square. */
import type { InstalledApp } from "./apps";

export function AppGlyph({ app }: { app: InstalledApp }) {
  const Icon = app.icon;
  return (
    <span
      aria-hidden="true"
      className="flex size-7 shrink-0 items-center justify-center rounded-md bg-fg/7 text-fg-2"
    >
      <Icon className="size-4" />
    </span>
  );
}
