import { KindIcon } from "@compozy/ui";
import type { LucideIcon } from "@compozy/ui/icons";

export function BrowserSettingLabel({ icon, children }: { icon: LucideIcon; children: string }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <KindIcon aria-hidden icon={icon} size="sm" tone="muted" />
      <span className="min-w-0 wrap-anywhere">{children}</span>
    </span>
  );
}
