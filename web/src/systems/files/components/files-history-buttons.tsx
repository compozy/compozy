import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { ArrowLeft, ArrowRight } from "@compozy/ui/icons";

import type { UseFilesAppPlaceResult } from "../hooks/use-files-app-place";
import { historyShortcuts } from "../lib/files-shortcuts";
import { FilesIconButton } from "./files-icon-button";

/** Back and Forward through the opened files, at the start of the viewer's header. */
export function FilesHistoryButtons({
  place,
}: {
  place: Pick<UseFilesAppPlaceResult, "canGoBack" | "canGoForward" | "goBack" | "goForward">;
}) {
  const locale = useLocale();

  const shortcuts = historyShortcuts();
  return (
    <>
      <FilesIconButton
        label={m.files_back({}, { locale })}
        shortcut={shortcuts.back}
        disabled={!place.canGoBack}
        data-testid="files-back"
        onClick={place.goBack}
      >
        <ArrowLeft aria-hidden className="rtl:rotate-180" />
      </FilesIconButton>
      <FilesIconButton
        label={m.files_forward({}, { locale })}
        shortcut={shortcuts.forward}
        disabled={!place.canGoForward}
        data-testid="files-forward"
        onClick={place.goForward}
      >
        <ArrowRight aria-hidden className="rtl:rotate-180" />
      </FilesIconButton>
    </>
  );
}
