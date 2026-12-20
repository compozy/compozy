import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import {
  ArrowLeft,
  CheckCircle2,
  ClockAlert,
  Download,
  ExternalLink,
  RefreshCw,
  ShieldOff,
  WifiOff,
} from "@compozy/ui/icons";

import { Button, Pill, Spinner } from "@compozy/ui";

import type { UpgradeInterval } from "@/systems/account/components/account-upgrade-sheet";
import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import type {
  AccountProvider,
  ComputerIconKind,
  ComputerPlatform,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { Locale } from "@compozy/i18n";
import { accountPlanOptions } from "../lib/plan-options";
import {
  CLOUD_DOWNLOAD_URL,
  CLOUD_OPEN_APP_URL,
  CLOUD_SUPPORT_EMAIL,
} from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import { providerDisplayName } from "../lib/provider-display-name";

function findPlanOption(interval: UpgradeInterval, locale: Locale) {
  const plans = accountPlanOptions(locale);
  return plans.find(option => option.interval === interval) ?? plans[0]!;
}

export interface CloudUpgradeAccountStripProps {
  email: string;
  provider: AccountProvider;
  ownerVerified?: boolean;
  switchLabel: string;
  onSignOut?: () => void;
}

export function CloudUpgradeComputerBadge({
  hostname,
  computerName,
  platform,
  iconKind,
}: {
  hostname?: string;
  computerName?: string;
  platform?: ComputerPlatform;
  iconKind?: ComputerIconKind;
}) {
  if (!hostname || !computerName || !platform || !iconKind) return null;
  return (
    <div className="inline-flex max-w-full items-center gap-1.5 rounded-pill border border-line bg-sunken px-2.5 py-1 text-eyebrow text-muted-foreground">
      <ComputerPlatformIcon
        className="size-4 bg-transparent"
        iconKind={iconKind}
        platform={platform}
        size="sm"
      />
      <span className="truncate font-medium text-fg">{computerName}</span>
      <span aria-hidden="true" className="text-faint">
        ·
      </span>
      <span className="truncate font-mono text-mono-id text-subtle">{hostname}</span>
    </div>
  );
}

/**
 * Signed-in account identity inset rendered inside the upgrade card.
 */
export function CloudUpgradeAccountStrip({
  email,
  provider,
  ownerVerified = false,
  switchLabel,
  onSignOut,
}: CloudUpgradeAccountStripProps) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 rounded-md bg-sunken px-3.5 py-2.5"
      data-slot="cloud-upgrade-account-strip"
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <CheckCircle2 aria-hidden="true" className="size-4 shrink-0 text-success" />
        <div className="min-w-0">
          <p className="wrap-anywhere text-small-body font-medium text-fg">{email}</p>
          <p className="text-eyebrow text-muted-foreground">
            {m.account_signed_in_with({}, { locale })}
            {providerDisplayName(provider)}
            {ownerVerified ? m.account_owner_verified({}, { locale }) : ""}
          </p>
        </div>
      </div>
      {onSignOut ? (
        <Button className="shrink-0" onClick={onSignOut} size="xs" type="button" variant="ghost">
          {switchLabel}
        </Button>
      ) : null}
    </div>
  );
}

export interface CloudUpgradeRedirectingViewProps {
  interval: UpgradeInterval;
  email: string;
  hostname?: string;
  onOpenStripe?: () => void;
  onBack?: () => void;
}

export function CloudUpgradeRedirectingView({
  interval,
  email,
  hostname,
  onOpenStripe,
  onBack,
}: CloudUpgradeRedirectingViewProps) {
  const locale = useLocale();

  const plan = findPlanOption(interval, locale);

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col items-center gap-3 pt-1 text-center">
        <span
          aria-hidden="true"
          className="inline-flex size-11 items-center justify-center rounded-lg bg-surface-2 text-fg-2"
        >
          <Spinner className="size-5" />
        </span>
        <div className="flex flex-col gap-1">
          <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
            {m.account_opening_stripe_checkout({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
            {hostname
              ? m.account_preparing_checkout_for_email_after_payment_youll_return(
                  { email, hostname },
                  { locale }
                )
              : m.account_preparing_checkout_for_email_youll_be_redirected_in(
                  { email },
                  { locale }
                )}
          </p>
        </div>
      </div>

      <div className="flex flex-col gap-2 rounded-md bg-sunken px-3.5 py-3 text-small-body">
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
          <span className="text-muted-foreground">{m.account_plan({}, { locale })}</span>
          <span className="font-medium text-fg tabular-nums">
            {plan.title} · {plan.price}
          </span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
          <span className="text-muted-foreground">{m.account_account({}, { locale })}</span>
          <span className="min-w-0 font-medium wrap-anywhere text-fg">{email}</span>
        </div>
      </div>

      <div className="flex flex-col gap-2 border-t border-line-soft pt-4">
        <Button className="w-full" onClick={onOpenStripe} size="cta-lg" type="button">
          <span>{m.account_open_stripe_checkout({}, { locale })}</span>
          <ExternalLink aria-hidden="true" className="size-3.5" />
        </Button>
        {onBack ? (
          <Button className="w-full" onClick={onBack} size="default" type="button" variant="ghost">
            <ArrowLeft aria-hidden="true" className="size-3.5" />
            <span>{m.account_back_to_plans({}, { locale })}</span>
          </Button>
        ) : null}
      </div>
    </div>
  );
}

export interface CloudUpgradeSuccessViewProps {
  interval: UpgradeInterval;
  email: string;
  onOpenApp?: () => void;
  onDownload?: () => void;
}

export function CloudUpgradeSuccessView({
  interval,
  email,
  onOpenApp,
  onDownload,
}: CloudUpgradeSuccessViewProps) {
  const locale = useLocale();

  const plan = findPlanOption(interval, locale);

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col items-center gap-3 pt-1 text-center">
        <span
          aria-hidden="true"
          className="inline-flex size-11 items-center justify-center rounded-lg bg-success-tint text-success"
        >
          <CheckCircle2 className="size-5" />
        </span>
        <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
          {m.account_youre_on_pro_open_compozyos_to_use_your({}, { locale })}
        </h1>
      </div>

      <div className="flex flex-col divide-y divide-line-soft border-t border-line-soft">
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_account({}, { locale })}</span>
          <span className="min-w-0 font-medium wrap-anywhere text-fg">{email}</span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_plan({}, { locale })}</span>
          <span className="font-medium text-fg tabular-nums">
            {plan.title} · {plan.price}
          </span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">Status</span>
          <Pill form="plain" tone="success">
            <Pill.Dot />
            {m.account_active({}, { locale })}
          </Pill>
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <Button
          className="w-full"
          nativeButton={false}
          render={
            <a
              aria-label={m.account_open_compozyos({}, { locale })}
              href={CLOUD_OPEN_APP_URL}
              onClick={event => {
                if (onOpenApp) {
                  event.preventDefault();
                  onOpenApp();
                }
              }}
            />
          }
          size="cta-lg"
        >
          {m.account_open_compozyos({}, { locale })}
        </Button>
        <Button
          className="w-full"
          nativeButton={false}
          render={
            <a
              aria-label={m.account_download_compozyos({}, { locale })}
              href={CLOUD_DOWNLOAD_URL}
              onClick={event => {
                if (onDownload) {
                  event.preventDefault();
                  onDownload();
                }
              }}
              rel="noreferrer"
              target="_blank"
            />
          }
          size="cta-lg"
          variant="secondary"
        >
          <Download aria-hidden="true" className="size-4" />
          <span>{m.account_download_compozyos({}, { locale })}</span>
        </Button>
      </div>

      <p className="text-center text-meta text-muted-foreground">
        {m.account_sign_in_with({}, { locale })}
        <span className="font-medium text-fg">{email}</span>
        {m.account_in_the_app({}, { locale })}
      </p>
    </div>
  );
}

export interface CloudUpgradeAlreadyProViewProps {
  email: string;
  provider: AccountProvider;
  interval: UpgradeInterval;
  renewsLabel?: string;
  hostedRoutesSummary?: string;
  onManageBilling?: () => void;
  onOpenApp?: () => void;
  onSignOut?: () => void;
}

export function CloudUpgradeAlreadyProView({
  email,
  provider,
  interval,
  renewsLabel: renewsLabelProp,
  hostedRoutesSummary: hostedRoutesSummaryProp,
  onManageBilling,
  onOpenApp,
  onSignOut,
}: CloudUpgradeAlreadyProViewProps) {
  const locale = useLocale();
  const hostedRoutesSummary =
    hostedRoutesSummaryProp === undefined
      ? m.account_3_of_10_used({}, { locale })
      : hostedRoutesSummaryProp;
  const renewsLabel =
    renewsLabelProp === undefined ? m.account_dec_22_2026({}, { locale }) : renewsLabelProp;

  const plan = findPlanOption(interval, locale);

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col items-center gap-3 pt-1 text-center">
        <span
          aria-hidden="true"
          className="inline-flex size-11 items-center justify-center rounded-lg bg-brand-tint text-brand-strong"
        >
          <CheckCircle2 className="size-5" />
        </span>
        <div className="flex flex-col gap-1">
          <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
            {m.account_youre_already_on_pro({}, { locale })}
          </h1>
          <p className="text-small-body text-muted-foreground">
            {m.account_switch_billing_interval_update_your_payment_method_or({}, { locale })}
          </p>
        </div>
      </div>

      <CloudUpgradeAccountStrip
        email={email}
        onSignOut={onSignOut}
        provider={provider}
        switchLabel={m.account_not_you({}, { locale })}
      />

      <div className="flex flex-col divide-y divide-line-soft border-t border-line-soft">
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_current_plan({}, { locale })}</span>
          <span className="font-medium text-fg tabular-nums">
            {plan.title} · {plan.price}
          </span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_renews({}, { locale })}</span>
          <span className="font-medium text-fg">{renewsLabel}</span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">
            {m.account_remote_computers({}, { locale })}
          </span>
          <span className="font-medium text-fg">{m.account_unlimited({}, { locale })}</span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_hosted_routes({}, { locale })}</span>
          <span className="font-medium text-fg tabular-nums">{hostedRoutesSummary}</span>
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <Button className="w-full" onClick={onManageBilling} size="cta-lg" type="button">
          <span>{m.account_manage_billing({}, { locale })}</span>
          <ExternalLink aria-hidden="true" className="size-3.5" />
        </Button>
        {onOpenApp ? (
          <Button
            className="w-full"
            nativeButton={false}
            render={
              <a
                aria-label={m.account_open_compozyos({}, { locale })}
                href={CLOUD_OPEN_APP_URL}
                onClick={event => {
                  event.preventDefault();
                  onOpenApp();
                }}
              />
            }
            size="default"
            variant="ghost"
          >
            {m.account_open_compozyos({}, { locale })}
          </Button>
        ) : null}
      </div>
    </div>
  );
}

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
