import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner } from "@compozy/ui";

export function SessionLoadOlderButton({
  isLoading,
  onClick,
}: {
  isLoading: boolean;
  onClick: () => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex justify-center py-2">
      <Button
        type="button"
        variant="neutral"
        size="sm"
        disabled={isLoading}
        aria-busy={isLoading}
        onClick={onClick}
        data-testid="load-older-session-messages"
      >
        {isLoading ? <Spinner aria-hidden="true" /> : null}
        {isLoading
          ? m.transcript_loading_older_messages({}, { locale })
          : m.transcript_load_older_messages({}, { locale })}
      </Button>
    </div>
  );
}
