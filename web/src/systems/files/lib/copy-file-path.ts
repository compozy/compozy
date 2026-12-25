import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { toast } from "@compozy/ui";

function copyText(text: string, copied: () => string, failed: () => string): void {
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  if (!clipboard || typeof clipboard.writeText !== "function") {
    toast.error(failed());
    return;
  }
  void clipboard.writeText(text).then(
    () => toast.success(copied()),
    () => toast.error(failed())
  );
}

/** Copies a path, relative or absolute, and confirms with a toast. */
export function copyFilePath(path: string): void {
  copyText(
    path,
    () => m.files_path_copied({}, { locale: getLocale() }),
    () => m.files_couldnt_copy_the_path({}, { locale: getLocale() })
  );
}

/** Copies a path that needs a read first; a root without a known folder is a failed copy. */
export function copyAbsoluteFilePath(resolve: () => Promise<string>): void {
  void resolve().then(copyFilePath, () =>
    toast.error(m.files_couldnt_copy_the_path({}, { locale: getLocale() }))
  );
}

export function copyFileName(name: string): void {
  copyText(
    name,
    () => m.files_name_copied({}, { locale: getLocale() }),
    () => m.files_couldnt_copy_the_name({}, { locale: getLocale() })
  );
}

export function copyFileContents(text: string): void {
  copyText(
    text,
    () => m.files_contents_copied({}, { locale: getLocale() }),
    () => m.files_couldnt_copy_the_contents({}, { locale: getLocale() })
  );
}
