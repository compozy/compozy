import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound, Unplug } from "@compozy/ui/icons";

import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  Icon,
  Spinner,
} from "@compozy/ui";

import type { ProviderProxyConnection } from "../hooks/use-provider-proxy";
import { formatClock } from "../lib/format";
import type { ProviderUsageProxyModel } from "../lib/view-model";

/** The daemon does not answer. It reconnects alone, so there is no step to take. */
export function ProviderUsageUnavailableNotice() {
  const locale = useLocale();
  return (
    <Alert className="mx-4 mt-2 w-auto shrink-0" variant="warning">
      <Icon as={Unplug} />
      <AlertTitle>{m.web_core_daemon_unavailable({}, { locale })}</AlertTitle>
      <AlertDescription>
        {m.web_core_showing_the_last_usage_this_window_received({}, { locale })}
      </AlertDescription>
    </Alert>
  );
}

/** The proxy does not answer: what that stops, how old the numbers are, and the one step. */
export function ProviderProxyOfflineNotice({
  proxy,
  connection,
}: {
  proxy: ProviderUsageProxyModel;
  connection?: ProviderProxyConnection;
}) {
  const locale = useLocale();
  return (
    <Alert className="mx-4 mt-3 w-auto shrink-0" variant="warning">
      <Icon as={Unplug} />
      <AlertTitle>{m.web_core_usage_proxy_does_not_answer({}, { locale })}</AlertTitle>
      <AlertDescription>
        {proxy.readAt === null
          ? m.web_core_usage_proxy_blocks_sessions({}, { locale })
          : m.web_core_usage_proxy_blocks_sessions_read_at(
              { time: formatClock(proxy.readAt, locale) },
              { locale }
            )}
      </AlertDescription>
      {connection?.check ? (
        <AlertAction>
          <Button
            aria-busy={connection.checking || undefined}
            disabled={connection.checking}
            onClick={connection.check}
            size="sm"
            variant="outline"
          >
            {connection.checking ? <Spinner aria-hidden="true" className="size-3" /> : null}
            {m.web_core_usage_proxy_check_again({}, { locale })}
          </Button>
        </AlertAction>
      ) : null}
    </Alert>
  );
}

/** Sessions use the proxy, but CompozyOS cannot read its accounts: no key yet, or the reason. */
export function ProviderProxyAccountsHidden({
  proxy,
  connection,
  onOpenSettings,
}: {
  proxy: ProviderUsageProxyModel;
  connection?: ProviderProxyConnection;
  onOpenSettings?: () => void;
}) {
  const locale = useLocale();
  const noKey = connection?.hasManagementKey === false;
  return (
    <div className="grid min-h-56 place-items-center px-6 py-4">
      <Empty
        action={
          onOpenSettings ? (
            <Button onClick={onOpenSettings} size="sm" variant="outline">
              {noKey
                ? m.web_core_usage_proxy_add_key({}, { locale })
                : m.web_core_usage_proxy_settings({}, { locale })}
            </Button>
          ) : undefined
        }
        description={
          noKey ? m.web_core_usage_proxy_needs_key({}, { locale }) : (proxy.message ?? undefined)
        }
        icon={KeyRound}
        size="compact"
        title={m.web_core_usage_proxy_accounts_not_visible({}, { locale })}
      />
    </div>
  );
}
