import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Button, Kbd, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ArrowLeft, ArrowRight } from "@compozy/ui/icons";

import type { UseFilesAppPlaceResult } from "../hooks/use-files-app-place";
import { historyShortcuts } from "../lib/files-shortcuts";

function HistoryButton({
  label,
  shortcut,
  disabled,
  onClick,
  testId,
  children,
}: {
  label: string;
  shortcut: string;
  disabled: boolean;
  onClick: () => void;
  testId: string;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={label}
            disabled={disabled}
            data-testid={testId}
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label} <Kbd>{shortcut}</Kbd>
      </TooltipContent>
    </Tooltip>
  );
}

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
      <HistoryButton
        label={m.files_back({}, { locale })}
        shortcut={shortcuts.back}
        disabled={!place.canGoBack}
        testId="files-back"
        onClick={place.goBack}
      >
        <ArrowLeft aria-hidden className="rtl:rotate-180" />
      </HistoryButton>
      <HistoryButton
        label={m.files_forward({}, { locale })}
        shortcut={shortcuts.forward}
        disabled={!place.canGoForward}
        testId="files-forward"
        onClick={place.goForward}
      >
        <ArrowRight aria-hidden className="rtl:rotate-180" />
      </HistoryButton>
    </>
  );
}
