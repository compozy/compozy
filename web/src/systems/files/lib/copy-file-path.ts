import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { toast } from "@compozy/ui";

/** Copies a root-relative path; the daemon never hands the client an absolute host path. */
export function copyFilePath(path: string): void {
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  if (!clipboard || typeof clipboard.writeText !== "function") {
    toast.error(m.files_couldnt_copy_the_path({}, { locale: getLocale() }));
    return;
  }
  void clipboard.writeText(path).then(
    () => toast.success(m.files_path_copied({}, { locale: getLocale() })),
    () => toast.error(m.files_couldnt_copy_the_path({}, { locale: getLocale() }))
  );
}
