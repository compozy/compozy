import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import {
  CloudOff,
  ExternalLink,
  Info,
  KeyRound,
  RefreshCw,
  ShieldCheck,
  TriangleAlert,
} from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, Button, Pill, Spinner } from "@compozy/ui";

import type {
  AccountDeviceFixture,
  AccountProvider,
  AccountStateFixture,
} from "@/systems/computers/mocks/remote-computers-types";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import type { AccountLoginResponse } from "../adapters/account-api";

function providerLabel(provider: AccountProvider | null, locale: Locale): string {
  return provider === "github"
    ? m.account_signed_in_with_github({}, { locale })
    : m.account_signed_in_with_google({}, { locale });
}

export interface AccountBannersProps {
  account: AccountStateFixture;
  downgradedNeedsProCount?: number;
  isOpeningBillingPortal?: boolean;
  onRetryCloud: () => void;
  onManageBilling?: () => void;
}

/**
 * Top-of-page notices for Settings → Account (`_uiux.md` U3):
 * - Cloud unreachable: warning and retry
 * - Payment failed (`past_due`): destructive alert + Manage billing
 * - Downgraded grace window: info alert
 */
export function AccountBanners({
  account,
  downgradedNeedsProCount = 0,
  isOpeningBillingPortal = false,
  onRetryCloud,
  onManageBilling,
}: AccountBannersProps) {
  const locale = useLocale();

  const showDowngradedBanner =
    account.signedIn &&
    (account.hostedRouteGraceDaysLeft !== null ||
      (account.plan === "free" && downgradedNeedsProCount > 0));

  return (
    <>
      {account.cloudUnreachable ? (
        <Alert className="gap-y-1 py-2.5" data-testid="account-cloud-unreachable" variant="warning">
          <CloudOff aria-hidden="true" />
          <AlertTitle className="flex flex-wrap items-center justify-between gap-2">
            <span>{m.account_cant_reach_compozy_cloud({}, { locale })}</span>
            <Button onClick={onRetryCloud} size="xs" type="button" variant="secondary">
              <RefreshCw aria-hidden="true" />
              {m.account_try_again({}, { locale })}
            </Button>
          </AlertTitle>
          <AlertDescription>
            {m.account_local_work_is_unaffected_cached_account_details_stay({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      {account.signedIn && account.paymentIssue ? (
        <Alert className="gap-y-1 py-2.5" data-testid="account-payment-issue" variant="destructive">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle className="flex flex-wrap items-center justify-between gap-2">
            <span>{m.account_payment_failed_update_your_card({}, { locale })}</span>
            {onManageBilling ? (
              <Button
                disabled={isOpeningBillingPortal}
                onClick={onManageBilling}
                size="xs"
                type="button"
                variant="secondary"
              >
                <ExternalLink aria-hidden="true" />
                {m.account_manage_billing({}, { locale })}
              </Button>
            ) : null}
          </AlertTitle>
          <AlertDescription>
            {m.account_pro_stays_active_while_stripe_retries_your_payment({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      {showDowngradedBanner ? (
        <Alert className="gap-y-1 py-2.5" data-testid="account-downgraded-banner" variant="info">
          <Info aria-hidden="true" />
          <AlertTitle>{m.account_pro_ended_1_computer_stays_active({}, { locale })}</AlertTitle>
          <AlertDescription>
            {account.hostedRouteGraceDaysLeft === 1
              ? m.account_grace_single({}, { locale })
              : account.hostedRouteGraceDaysLeft !== null
                ? m.account_your_most_recently_used_computer_stays_connected_over(
                    { hosted_route_grace_days_left: account.hostedRouteGraceDaysLeft },
                    { locale }
                  )
                : m.account_your_most_recently_used_computer_stays_connected_over_lan_and_ssh(
                    {},
                    { locale }
                  )}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}

export interface AccountIdentitySectionProps {
  account: AccountStateFixture;
  currentDevice: AccountDeviceFixture | undefined;
  linkMismatchNotice?: boolean;
  loginAttempt?: AccountLoginResponse | null;
  loginError?: string | null;
  isStartingLogin?: boolean;
  onStartSignIn?: (provider: AccountProvider) => void;
  onCancelSignIn?: () => void;
  onRequestUnlink?: () => void;
  onRequestSignOut: () => void;
}

function SignedOutIdentityCard({
  loginAttempt,
  loginError,
  isStartingLogin,
  onStartSignIn,
  onCancelSignIn,
}: Pick<
  AccountIdentitySectionProps,
  "loginAttempt" | "loginError" | "isStartingLogin" | "onStartSignIn" | "onCancelSignIn"
>) {
  const locale = useLocale();

  return (
    <SettingsGroup data-testid="account-identity" title={m.account_profile({}, { locale })}>
      {loginAttempt ? (
        <div
          className="flex flex-col gap-3 px-4 py-4"
          data-testid="account-sign-in-waiting"
          role="status"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="inline-flex items-center gap-2 text-small-body font-medium text-fg-strong">
              <Spinner aria-hidden="true" className="size-3.5" />
              <span>{m.account_continue_in_your_browser({}, { locale })}</span>
            </span>
            {onCancelSignIn ? (
              <Button onClick={onCancelSignIn} size="xs" type="button" variant="outline">
                {m.account_cancel({}, { locale })}
              </Button>
            ) : null}
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <code
              className="rounded-md border border-line bg-code-bg px-3 py-1.5 font-mono text-base font-semibold tracking-widest text-fg-strong select-all"
              dir="ltr"
              data-testid="account-sign-in-code"
            >
              {loginAttempt.user_code}
            </code>
            <a
              className="inline-flex items-center gap-1.5 text-small-body font-medium text-fg underline underline-offset-3"
              href={loginAttempt.verification_uri_complete || loginAttempt.verification_uri}
              rel="noreferrer"
              target="_blank"
            >
              {m.account_open_verification_page({}, { locale })}
              <ExternalLink aria-hidden="true" className="size-3.5" />
            </a>
          </div>
          <p className="text-meta text-muted-foreground">
            {m.account_check_that_your_browser_shows_the_same_code({}, { locale })}
          </p>
        </div>
      ) : (
        <SettingRow
          control={
            <div className="flex flex-wrap items-center gap-2">
              <Button
                disabled={isStartingLogin || !onStartSignIn}
                onClick={() => onStartSignIn?.("google")}
                size="sm"
                type="button"
                variant="secondary"
              >
                {m.account_continue_with_google({}, { locale })}
              </Button>
              <Button
                disabled={isStartingLogin || !onStartSignIn}
                onClick={() => onStartSignIn?.("github")}
                size="sm"
                type="button"
                variant="outline"
              >
                {m.account_continue_with_github({}, { locale })}
              </Button>
            </div>
          }
          description={m.account_sign_in_to_add_remote_computers_manage_devices({}, { locale })}
          label={m.account_not_signed_in({}, { locale })}
        />
      )}
      {loginError ? (
        <div
          className="border-t border-line-soft px-4 py-2.5 text-form-hint wrap-anywhere text-destructive"
          role="alert"
        >
          {loginError}
        </div>
      ) : null}
    </SettingsGroup>
  );
}

function LinkOnlyIdentityCard({
  email,
  linkMismatchNotice,
  isStartingLogin,
  onStartSignIn,
  onRequestUnlink,
}: {
  email: string;
  linkMismatchNotice: boolean;
  isStartingLogin: boolean;
  onStartSignIn?: (provider: AccountProvider) => void;
  onRequestUnlink?: () => void;
}) {
  const locale = useLocale();

  return (
    <SettingsGroup data-testid="account-identity" title={m.account_profile({}, { locale })}>
      <SettingRow
        control={
          <Button
            disabled={isStartingLogin || !onStartSignIn}
            onClick={() => onStartSignIn?.("google")}
            size="sm"
            type="button"
          >
            {m.account_sign_in({}, { locale })}
          </Button>
        }
        description={m.account_sign_in_on_this_computer_to_manage_your({}, { locale })}
        label={m.account_linked_to_email_for_remote_access({ email }, { locale })}
      />
      {linkMismatchNotice ? (
        <div
          className="flex flex-wrap items-center justify-between gap-3 border-t border-line-soft bg-warning-tint/50 px-4 py-3"
          data-testid="account-link-mismatch-notice"
          role="alert"
        >
          <div className="flex min-w-0 grow basis-48 items-start gap-2.5 wrap-anywhere text-small-body text-fg">
            <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warning" />
            <span>
              {m.account_this_computer_is_linked_to({}, { locale })}
              {email}
              {m.account_for_remote_access_unlink_it_before_signing_in({}, { locale })}
            </span>
          </div>
          <Button
            className="shrink-0"
            onClick={onRequestUnlink}
            size="sm"
            type="button"
            variant="outline"
          >
            {m.account_unlink({}, { locale })}
          </Button>
        </div>
      ) : null}
    </SettingsGroup>
  );
}

function TokenIdentityCard({ account }: { account: AccountStateFixture }) {
  const locale = useLocale();

  const tokenName = account.tokenName ?? "ci";
  return (
    <SettingsGroup data-testid="account-identity" title={m.account_profile({}, { locale })}>
      <SettingRow
        control={
          <Pill size="xs" tone="neutral">
            <KeyRound aria-hidden="true" className="size-3" />
            {m.account_local_use_only({}, { locale })}
          </Pill>
        }
        description={m.account_email_signed_in_via_compozy_account_token_sign(
          { email: account.email },
          { locale }
        )}
        label={m.account_account_token_token_name({ token_name: tokenName }, { locale })}
      />
    </SettingsGroup>
  );
}

function SessionIdentityCard({
  account,
  isAdmin,
  onRequestSignOut,
}: {
  account: AccountStateFixture;
  isAdmin: boolean;
  onRequestSignOut: () => void;
}) {
  const locale = useLocale();

  const showTierPill = !account.paymentIssue && !account.cancelAtPeriodEnd;
  const subtitle = `${account.email} · ${providerLabel(account.provider, locale)}`;

  return (
    <SettingsGroup data-testid="account-identity" title={m.account_profile({}, { locale })}>
      <SettingRow
        control={
          <div>
            <Button onClick={onRequestSignOut} size="sm" type="button" variant="outline">
              {m.account_sign_out({}, { locale })}
            </Button>
          </div>
        }
        description={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            <span>{subtitle}</span>
            <span aria-hidden="true">·</span>
            {isAdmin ? (
              <span className="inline-flex items-center gap-1 text-fg">
                <ShieldCheck aria-hidden="true" className="size-3.5 text-info" />
                <span>{m.account_trusted_for_admin({}, { locale })}</span>
              </span>
            ) : (
              <span>{m.account_standard_device({}, { locale })}</span>
            )}
          </span>
        }
        label={
          <span className="inline-flex flex-wrap items-center gap-2">
            <span>{account.name}</span>
            {showTierPill ? (
              <Pill size="xs" tone={account.plan === "pro" ? "brand" : "neutral"}>
                {account.plan === "pro" ? "Pro" : m.account_free({}, { locale })}
              </Pill>
            ) : null}
          </span>
        }
      />
    </SettingsGroup>
  );
}

export function AccountIdentitySection({
  account,
  currentDevice,
  linkMismatchNotice = false,
  loginAttempt = null,
  loginError = null,
  isStartingLogin = false,
  onStartSignIn,
  onCancelSignIn,
  onRequestUnlink,
  onRequestSignOut,
}: AccountIdentitySectionProps) {
  if (!account.signedIn) {
    return (
      <SignedOutIdentityCard
        isStartingLogin={isStartingLogin}
        loginAttempt={loginAttempt}
        loginError={loginError}
        onCancelSignIn={onCancelSignIn}
        onStartSignIn={onStartSignIn}
      />
    );
  }
  if (account.source === "host_link") {
    return (
      <LinkOnlyIdentityCard
        email={account.email}
        isStartingLogin={isStartingLogin}
        linkMismatchNotice={linkMismatchNotice}
        onRequestUnlink={onRequestUnlink}
        onStartSignIn={onStartSignIn}
      />
    );
  }
  if (account.source === "account_token") {
    return <TokenIdentityCard account={account} />;
  }
  return (
    <SessionIdentityCard
      account={account}
      isAdmin={Boolean(currentDevice?.admin)}
      onRequestSignOut={onRequestSignOut}
    />
  );
}
