import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";

import type { FileViewerMode } from "./file-preview";

export const FILE_VIEWER_MODES: readonly FileViewerMode[] = ["source", "preview", "split"];

export function isFileViewerMode(value: unknown): value is FileViewerMode {
  return value === "source" || value === "preview" || value === "split";
}

export function fileViewerModeLabel(mode: FileViewerMode, locale: Locale): string {
  switch (mode) {
    case "source":
      return m.files_source({}, { locale });
    case "preview":
      return m.files_preview({}, { locale });
    case "split":
      return m.files_split({}, { locale });
  }
}
