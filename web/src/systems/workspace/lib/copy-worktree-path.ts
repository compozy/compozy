import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import { toast } from "@compozy/ui";

/** Copies the absolute checkout path with one failure contract across workspace menus. */
export function copyWorktreePath(path: string, locale: Locale = getLocale()): void {
  if (!navigator.clipboard || typeof navigator.clipboard.writeText !== "function") {
    toast.error(m.workspace_could_not_copy_the_path({}, { locale }));
    return;
  }
  try {
    void navigator.clipboard.writeText(path).then(
      () => toast.success(m.workspace_path_copied({}, { locale })),
      () => toast.error(m.workspace_could_not_copy_the_path({}, { locale }))
    );
  } catch {
    toast.error(m.workspace_could_not_copy_the_path({}, { locale }));
  }
}
