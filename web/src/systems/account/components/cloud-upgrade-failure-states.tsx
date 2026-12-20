import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { ClockAlert, RefreshCw, ShieldOff, WifiOff } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import type { AccountProvider } from "@/systems/computers/mocks/remote-computers-fixtures";
import { CLOUD_SUPPORT_EMAIL } from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import { CloudUpgradeAccountStrip } from "./cloud-upgrade-states";

export interface CloudUpgradeUnavailableViewProps {
  onTryAgain?: () => void;
}

export function CloudUpgradeUnavailableView({ onTryAgain }: CloudUpgradeUnavailableViewProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col items-center gap-3 pt-1 text-center">
        <span
          aria-hidden="true"
          className="inline-flex size-11 items-center justify-center rounded-lg bg-warning-tint text-warning"
        >
          <WifiOff className="size-5" />
        </span>
        <div className="flex flex-col gap-1.5">
          <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
            {m.account_cant_reach_compozy_cloud_9({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
            {m.account_local_work_is_unaffected_try_again_in_a({}, { locale })}
          </p>
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <Button className="w-full" onClick={onTryAgain} size="cta-lg" type="button">
          <RefreshCw aria-hidden="true" className="size-3.5" />
          <span>{m.account_try_again({}, { locale })}</span>
        </Button>
      </div>
    </div>
  );
}

export interface CloudUpgradeBlockedAccountViewProps {
  kind: "suspended" | "deleting";
  email?: string;
  provider?: AccountProvider | null;
  onSignOut?: () => void;
}

export function CloudUpgradeBlockedAccountView({
  kind,
  email,
  provider,
  onSignOut,
}: CloudUpgradeBlockedAccountViewProps) {
  const locale = useLocale();

  const isSuspended = kind === "suspended";

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col items-center gap-3 pt-1 text-center">
        <span
          aria-hidden="true"
          className={
            isSuspended
              ? "inline-flex size-11 items-center justify-center rounded-lg bg-destructive-tint text-destructive"
              : "inline-flex size-11 items-center justify-center rounded-lg bg-warning-tint text-warning"
          }
        >
          {isSuspended ? <ShieldOff className="size-5" /> : <ClockAlert className="size-5" />}
        </span>
        <div className="flex flex-col gap-1.5">
          <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
            {isSuspended
              ? m.account_this_account_is_suspended({}, { locale })
              : m.account_your_account_is_being_deleted({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
            {isSuspended ? (
              <>
                {m.account_contact({}, { locale })}{" "}
                <a
                  className="font-medium text-fg underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg-strong"
                  href={`mailto:${CLOUD_SUPPORT_EMAIL}`}
                >
                  {CLOUD_SUPPORT_EMAIL}
                </a>
                .
              </>
            ) : (
              m.account_try_again_in_a_few_minutes({}, { locale })
            )}
          </p>
        </div>
      </div>

      {email && provider ? (
        <CloudUpgradeAccountStrip
          email={email}
          onSignOut={onSignOut}
          provider={provider}
          switchLabel={m.account_not_you({}, { locale })}
        />
      ) : null}
    </div>
  );
}
