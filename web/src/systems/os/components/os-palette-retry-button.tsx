import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import { focusActivePaletteFrame, keepEnterKey } from "./os-command-palette-focus";

/** Reads a view again. The button goes away with the failure, so the field takes the focus back. */
export function OsPaletteRetryButton({
  className,
  onRetry,
  testId,
  variant = "secondary",
}: {
  className?: string;
  onRetry: () => void;
  testId?: string;
  variant?: "outline" | "secondary";
}) {
  const locale = useLocale();
  return (
    <Button
      className={className}
      data-testid={testId}
      size="sm"
      type="button"
      variant={variant}
      onClick={event => {
        focusActivePaletteFrame(event.currentTarget.closest<HTMLElement>("[data-slot='command']"));
        onRetry();
      }}
      onKeyDown={keepEnterKey}
    >
      {m.shell_retry({}, { locale })}
    </Button>
  );
}
