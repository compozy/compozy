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
import { providerProxyReason } from "../lib/error-reason";
import { formatClock } from "../lib/format";
import { needsManagementKey } from "../lib/proxy-state";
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

function SilentProxyText({ proxy }: { proxy: ProviderUsageProxyModel }) {
  const locale = useLocale();
  const time = proxy.readAt === null ? null : formatClock(proxy.readAt, locale);
  if (proxy.state === "checking") {
    return time === null ? null : (
      <AlertDescription>
        {m.web_core_usage_proxy_numbers_from({ time }, { locale })}
      </AlertDescription>
    );
  }
  return (
    <AlertDescription>
      {time === null
        ? m.web_core_usage_proxy_blocks_sessions({}, { locale })
        : m.web_core_usage_proxy_blocks_sessions_read_at({ time }, { locale })}
    </AlertDescription>
  );
}

/**
 * The proxy does not answer: what that stops, how old the numbers are, and the one step. While a
 * check runs the same notice says only that, and it warns about nothing.
 */
export function ProviderProxySilentNotice({
  proxy,
  connection,
}: {
  proxy: ProviderUsageProxyModel;
  connection?: ProviderProxyConnection;
}) {
  const locale = useLocale();
  const checking = proxy.state === "checking";
  return (
    <Alert
      className="mx-4 mt-3 w-auto shrink-0"
      role={checking ? "status" : "alert"}
      variant={checking ? "neutral" : "warning"}
    >
      {checking ? <Spinner aria-hidden="true" /> : <Icon as={Unplug} />}
      <AlertTitle>
        {checking
          ? m.web_core_usage_proxy_checking({}, { locale })
          : m.web_core_usage_proxy_does_not_answer({}, { locale })}
      </AlertTitle>
      <SilentProxyText proxy={proxy} />
      {connection?.check ? (
        <AlertAction>
          <Button
            aria-busy={connection.checking || undefined}
            disabled={connection.checking}
            onClick={connection.check}
            size="sm"
            variant="outline"
          >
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
  onAddManagementKey,
}: {
  proxy: ProviderUsageProxyModel;
  connection?: ProviderProxyConnection;
  onOpenSettings?: () => void;
  onAddManagementKey?: () => void;
}) {
  const locale = useLocale();
  const noKey = needsManagementKey(proxy, connection?.hasManagementKey);
  const onStep = noKey ? onAddManagementKey : onOpenSettings;
  return (
    <div className="grid min-h-56 place-items-center px-6 py-4">
      <Empty
        action={
          onStep ? (
            <Button onClick={onStep} size="sm" variant="outline">
              {noKey
                ? m.web_core_usage_proxy_add_key({}, { locale })
                : m.web_core_usage_proxy_settings({}, { locale })}
            </Button>
          ) : undefined
        }
        description={
          noKey
            ? m.web_core_usage_proxy_needs_key({}, { locale })
            : proxy.reason
              ? providerProxyReason(proxy.reason, locale)
              : undefined
        }
        icon={KeyRound}
        size="compact"
        title={m.web_core_usage_proxy_accounts_not_visible({}, { locale })}
      />
    </div>
  );
}
