import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, WifiOff } from "@compozy/ui/icons";

import { Alert, Button } from "@compozy/ui";

export interface RemoteOfflineComposerBannerProps {
  computerName: string;
  onReconnect?: () => void;
}

/**
 * Remote-session offline banner shown above the read-only composer when the
 * session's computer is offline (`_uiux.md` U6). Keeps the last loaded
 * transcript readable while explaining why prompts cannot be sent.
 */
export function RemoteOfflineComposerBanner({
  computerName,
  onReconnect,
}: RemoteOfflineComposerBannerProps) {
  const locale = useLocale();

  return (
    <div
      className="mx-auto flex w-full max-w-3xl items-center gap-3 px-6 pt-2 pb-5"
      data-testid="remote-offline-composer-banner"
    >
      <Alert
        className="flex flex-1 items-center gap-3 border-line px-3 py-2.5"
        role="status"
        variant="neutral"
      >
        <span className="flex min-w-0 flex-1 items-center gap-3 text-muted-foreground">
          <WifiOff aria-hidden="true" className="size-4 shrink-0" />
          <span className="min-w-0 flex-1">
            {computerName}{" "}
            {m.composer_is_offline_showing_the_last_messages_loaded_in({}, { locale })}
          </span>
        </span>
        {onReconnect ? (
          <Button onClick={onReconnect} size="xs" type="button" variant="secondary">
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
            {m.composer_reconnect({}, { locale })}
          </Button>
        ) : null}
      </Alert>
    </div>
  );
}
