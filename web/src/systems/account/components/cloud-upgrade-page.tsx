import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { AlertTriangle, CircleAlert, ExternalLink } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  Disclosure,
  Pill,
  RadioCardGroup,
  type RadioCardGroupOption,
} from "@compozy/ui";

import type { UpgradeInterval } from "@/systems/account/components/account-upgrade-sheet";
import type {
  AccountProvider,
  ComputerIconKind,
  ComputerPlatform,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { Locale } from "@compozy/i18n";
import { accountPlanOptions } from "../lib/plan-options";
import {
  SIGN_IN_PRIVACY_URL,
  SIGN_IN_TERMS_URL,
} from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import {
  CloudUpgradeAccountStrip,
  CloudUpgradeAlreadyProView,
  CloudUpgradeBlockedAccountView,
  CloudUpgradeComputerBadge,
  CloudUpgradeRedirectingView,
  CloudUpgradeSuccessView,
  CloudUpgradeUnavailableView,
} from "./cloud-upgrade-states";
import {
  CloudPageChrome,
  SignInProviderButton,
  type CloudLegalLinkKind,
} from "./sign-in-provider-buttons";

export type CloudUpgradeStatus =
  | "ready"
  | "redirecting"
  | "success"
  | "already_pro"
  | "rate_limited"
  | "cloud_unavailable"
  | "suspended"
  | "deleting";

/** Art-panel line per status: the offer only while buying, a neutral line when blocked. */
function stageStatement(status: CloudUpgradeStatus, locale: Locale) {
  if (status === "ready" || status === "redirecting")
    return m.account_free_on_your_computer_pro_across_all_of({}, { locale });
  if (status === "success" || status === "already_pro")
    return m.account_your_computers_reachable_from_anywhere({}, { locale });
  return m.account_your_agents_on_all_your_computers({}, { locale });
}

function buildPlanOptions(locale: Locale): RadioCardGroupOption<UpgradeInterval>[] {
  return accountPlanOptions(locale).map(option => {
    const isAnnual = option.interval === "year";
    const badge = isAnnual ? m.account_save_33({}, { locale }) : option.badge;
    const cadenceDetail = isAnnual
      ? m.account_usd_6_67_month_billed_yearly({}, { locale })
      : option.cadenceDetail;

    return {
      value: option.interval,
      title: option.title,
      badge: badge ? (
        <Pill size="xs" tone="brand">
          {badge}
        </Pill>
      ) : undefined,
      description: (
        <span className="mt-0.5 flex flex-col gap-0.5">
          <span className="text-body font-semibold text-fg-strong tabular-nums">
            {option.price}
          </span>
          <span className="text-eyebrow text-muted-foreground">{cadenceDetail}</span>
        </span>
      ),
      className: "p-3",
    };
  });
}

function LegalInlineLink({
  kind,
  label,
  onOpenLegalLink,
}: {
  kind: "terms" | "privacy";
  label: string;
  onOpenLegalLink?: (kind: CloudLegalLinkKind) => void;
}) {
  const href = kind === "terms" ? SIGN_IN_TERMS_URL : SIGN_IN_PRIVACY_URL;
  return (
    <a
      className="text-fg-2 underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg"
      href={href}
      onClick={event => {
        if (onOpenLegalLink) {
          event.preventDefault();
          onOpenLegalLink(kind);
        }
      }}
      rel="noreferrer"
      target="_blank"
    >
      {label}
    </a>
  );
}

interface CloudUpgradeReadyViewProps {
  hostname?: string;
  computerName?: string;
  ownerEmail: string;
  signedInProvider: AccountProvider | null;
  interval: UpgradeInterval;
  checkoutCancelled: boolean;
  isRateLimited: boolean;
  retryAfterSeconds: number;
  promoOpen: boolean;
  onPromoOpenChange: (open: boolean) => void;
  onSelectProvider?: (provider: AccountProvider) => void;
  onSignOut?: () => void;
  onIntervalChange: (next: UpgradeInterval) => void;
  onContinueToCheckout?: (interval: UpgradeInterval) => void;
  onOpenLegalLink?: (kind: CloudLegalLinkKind) => void;
}

function CloudUpgradeAccountStep({
  hostname,
  ownerEmail,
  signedInProvider,
  isRateLimited,
  onSelectProvider,
  onSignOut,
  onOpenLegalLink,
}: Pick<
  CloudUpgradeReadyViewProps,
  | "hostname"
  | "ownerEmail"
  | "signedInProvider"
  | "isRateLimited"
  | "onSelectProvider"
  | "onSignOut"
  | "onOpenLegalLink"
>) {
  const locale = useLocale();
  const isHostedFlow = Boolean(hostname);
  return (
    <div className="flex flex-col gap-2.5">
      <span className="eyebrow text-subtle">{m.account_1_account({}, { locale })}</span>
      {signedInProvider ? (
        <CloudUpgradeAccountStrip
          email={ownerEmail}
          onSignOut={onSignOut}
          ownerVerified={isHostedFlow}
          provider={signedInProvider}
          switchLabel={
            isHostedFlow ? m.account_change({}, { locale }) : m.account_not_you({}, { locale })
          }
        />
      ) : (
        <div className="flex flex-col gap-2.5">
          <div className="flex flex-col gap-2">
            <SignInProviderButton
              disabled={isRateLimited}
              onClick={() => onSelectProvider?.("google")}
              provider="google"
            />
            <SignInProviderButton
              disabled={isRateLimited}
              onClick={() => onSelectProvider?.("github")}
              provider="github"
            />
          </div>
          <p className="text-center text-meta leading-relaxed text-subtle">
            {m.account_by_continuing_you_agree_to_the({}, { locale })}{" "}
            <LegalInlineLink
              kind="terms"
              label={m.account_terms({}, { locale })}
              onOpenLegalLink={onOpenLegalLink}
            />
            {m.account_and_article({}, { locale })}{" "}
            <LegalInlineLink
              kind="privacy"
              label={m.account_privacy_policy({}, { locale })}
              onOpenLegalLink={onOpenLegalLink}
            />
            .
          </p>
        </div>
      )}
    </div>
  );
}

function CloudUpgradeReadyView({
  hostname,
  computerName,
  signedInProvider,
  interval,
  checkoutCancelled,
  isRateLimited,
  retryAfterSeconds,
  promoOpen,
  onPromoOpenChange,
  onIntervalChange,
  onContinueToCheckout,
  ...account
}: CloudUpgradeReadyViewProps) {
  const locale = useLocale();

  const isHostedFlow = Boolean(hostname);
  const checkoutDisabled = signedInProvider === null || isRateLimited;
  const planOptions = buildPlanOptions(locale);

  return (
    <>
      <div className="flex flex-col gap-1">
        <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong">
          {isHostedFlow
            ? m.account_upgrade_to_compozy_pro({}, { locale })
            : m.account_get_compozy_pro({}, { locale })}
        </h1>
        <p className="text-small-body leading-relaxed text-muted-foreground">
          {isHostedFlow && computerName ? (
            <>
              {m.account_sign_in_to_confirm_you_own({}, { locale })}
              <span className="font-medium text-fg">{computerName}</span>
              {m.account_then_choose_a_plan_to_restore_its_hosted({}, { locale })}
            </>
          ) : (
            m.account_unlimited_remote_computers_hosted_routes_phone_access_and({}, { locale })
          )}
        </p>
      </div>

      {checkoutCancelled ? (
        <Alert variant="default">
          <CircleAlert aria-hidden="true" />
          <AlertDescription className="text-fg">
            {m.account_checkout_was_cancelled_nothing_was_charged({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      {isRateLimited ? (
        <Alert variant="warning">
          <AlertTriangle aria-hidden="true" />
          <AlertDescription className="text-fg">
            {m.account_too_many_requests_try_again_in({}, { locale })}
            {retryAfterSeconds}
            {retryAfterSeconds === 1
              ? m.account_one_second({}, { locale })
              : m.account_seconds({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      <CloudUpgradeAccountStep
        {...account}
        hostname={hostname}
        signedInProvider={signedInProvider}
        isRateLimited={isRateLimited}
      />

      <div className="flex flex-col gap-2.5 border-t border-line-soft pt-4">
        <span className="eyebrow text-subtle">{m.account_2_plan({}, { locale })}</span>
        <RadioCardGroup
          aria-label={m.account_choose_a_pro_billing_period({}, { locale })}
          className="grid-cols-1 gap-2"
          onValueChange={onIntervalChange}
          options={planOptions}
          value={interval}
        />
        <p className="text-eyebrow text-muted-foreground">
          {m.account_prices_in_usd_plus_applicable_taxes_calculated_at({}, { locale })}
        </p>
        {!isHostedFlow ? (
          <Disclosure
            label={m.account_have_a_promotion_code({}, { locale })}
            onOpenChange={onPromoOpenChange}
            open={promoOpen}
            size="sm"
            variant="inline"
          >
            <p className="rounded-md bg-sunken px-3 py-2 text-meta leading-relaxed text-muted-foreground">
              {m.account_promotion_and_migration_codes_are_entered_on_the({}, { locale })}
            </p>
          </Disclosure>
        ) : null}
      </div>

      <div className="flex flex-col gap-2 pt-0.5">
        <Button
          className="w-full"
          disabled={checkoutDisabled}
          onClick={() => onContinueToCheckout?.(interval)}
          size="cta-lg"
          type="button"
        >
          <span>{m.account_continue_to_checkout({}, { locale })}</span>
          <ExternalLink aria-hidden="true" className="size-3.5" />
        </Button>
        {signedInProvider === null ? (
          <p className="text-center text-eyebrow text-subtle">
            {m.account_sign_in_above_to_continue_to_checkout({}, { locale })}
          </p>
        ) : isHostedFlow && hostname ? (
          <p className="text-center text-eyebrow text-subtle">
            {m.account_opens_stripe_checkout_and_returns_to({}, { locale })}
            {hostname}.
          </p>
        ) : null}
      </div>
    </>
  );
}

export interface CloudUpgradePageProps {
  /** Present on the hosted-route phone flow (`?hostname=<host>`, U8); omitted on `/billing/upgrade` (U12). */
  hostname?: string;
  computerName?: string;
  platform?: ComputerPlatform;
  iconKind?: ComputerIconKind;
  ownerEmail: string;
  status?: CloudUpgradeStatus;
  signedInProvider?: AccountProvider | null;
  interval?: UpgradeInterval;
  /** Shown after returning from a cancelled Stripe Checkout session (`checkout=cancelled`). */
  checkoutCancelled?: boolean;
  /** Opens the inline promotion-code note explaining that codes are entered in Stripe Checkout. */
  initialPromoNoteOpen?: boolean;
  /** Retry-After countdown in seconds when `status === "rate_limited"`. */
  retryAfterSeconds?: number;
  renewsLabel?: string;
  hostedRoutesSummary?: string;
  onSelectProvider?: (provider: AccountProvider) => void;
  onSignOut?: () => void;
  onIntervalChange?: (interval: UpgradeInterval) => void;
  onContinueToCheckout?: (interval: UpgradeInterval) => void;
  onOpenStripe?: () => void;
  onBackToPlans?: () => void;
  onManageBilling?: () => void;
  onOpenApp?: () => void;
  onDownload?: () => void;
  onTryAgain?: () => void;
  onOpenLegalLink?: (kind: CloudLegalLinkKind) => void;
  className?: string;
}

/**
 * Reusable `cloud.compozy.com/billing/upgrade` page shared by:
 * - U8 (`?hostname=<host>`): phone/browser flow from an expired hosted route
 * - U12 (no `hostname`): standalone web purchase flow from `compozy.com/pricing`
 */
export function CloudUpgradePage({
  hostname,
  computerName,
  platform,
  iconKind,
  ownerEmail,
  status = "ready",
  signedInProvider = null,
  interval: controlledInterval,
  checkoutCancelled = false,
  initialPromoNoteOpen = false,
  retryAfterSeconds = 45,
  renewsLabel,
  hostedRoutesSummary,
  onSelectProvider,
  onSignOut,
  onIntervalChange,
  onContinueToCheckout,
  onOpenStripe,
  onBackToPlans,
  onManageBilling,
  onOpenApp,
  onDownload,
  onTryAgain,
  onOpenLegalLink,
  className,
}: CloudUpgradePageProps) {
  const locale = useLocale();
  const initialInterval = controlledInterval ?? "year";
  const [uncontrolledInterval, setUncontrolledInterval] =
    useState<UpgradeInterval>(initialInterval);
  const [promoOpen, setPromoOpen] = useState(initialPromoNoteOpen);

  const interval = controlledInterval ?? uncontrolledInterval;
  const selectInterval = (next: UpgradeInterval) => {
    setUncontrolledInterval(next);
    onIntervalChange?.(next);
  };

  return (
    <CloudPageChrome
      belowCard={
        <CloudUpgradeAccessNote hostname={hostname} computerName={computerName} status={status} />
      }
      cardClassName="p-5 sm:p-6"
      className={className}
      dataCloudKind={`billing-${status}`}
      dataSlot="cloud-upgrade-page"
      headerAccessory={
        <CloudUpgradeComputerBadge
          hostname={hostname}
          computerName={computerName}
          platform={platform}
          iconKind={iconKind}
        />
      }
      maxWidthClass="max-w-[440px]"
      onOpenLegalLink={onOpenLegalLink}
      statement={stageStatement(status, locale)}
      visual={status === "success" ? "converge" : "cone"}
    >
      {status === "redirecting" ? (
        <CloudUpgradeRedirectingView
          email={ownerEmail}
          hostname={hostname}
          interval={interval}
          onBack={onBackToPlans}
          onOpenStripe={onOpenStripe}
        />
      ) : null}

      {status === "success" ? (
        <CloudUpgradeSuccessView
          email={ownerEmail}
          interval={interval}
          onDownload={onDownload}
          onOpenApp={onOpenApp}
        />
      ) : null}

      {status === "already_pro" && signedInProvider ? (
        <CloudUpgradeAlreadyProView
          email={ownerEmail}
          hostedRoutesSummary={hostedRoutesSummary}
          interval={interval}
          onManageBilling={onManageBilling}
          onOpenApp={onOpenApp}
          onSignOut={onSignOut}
          provider={signedInProvider}
          renewsLabel={renewsLabel}
        />
      ) : null}

      {status === "cloud_unavailable" ? (
        <CloudUpgradeUnavailableView onTryAgain={onTryAgain} />
      ) : null}

      {status === "suspended" || status === "deleting" ? (
        <CloudUpgradeBlockedAccountView
          email={ownerEmail}
          kind={status}
          onSignOut={onSignOut}
          provider={signedInProvider}
        />
      ) : null}

      {status === "ready" || status === "rate_limited" ? (
        <CloudUpgradeReadyView
          checkoutCancelled={checkoutCancelled}
          computerName={computerName}
          hostname={hostname}
          interval={interval}
          isRateLimited={status === "rate_limited"}
          onContinueToCheckout={onContinueToCheckout}
          onIntervalChange={selectInterval}
          onOpenLegalLink={onOpenLegalLink}
          onPromoOpenChange={setPromoOpen}
          onSelectProvider={onSelectProvider}
          onSignOut={onSignOut}
          ownerEmail={ownerEmail}
          promoOpen={promoOpen}
          retryAfterSeconds={retryAfterSeconds}
          signedInProvider={signedInProvider}
        />
      ) : null}
    </CloudPageChrome>
  );
}

function CloudUpgradeAccessNote({
  hostname,
  computerName,
  status,
}: Pick<CloudUpgradePageProps, "hostname" | "computerName" | "status">) {
  const locale = useLocale();

  if (!hostname || !computerName || status !== "ready") return null;
  return (
    <p className="text-center text-eyebrow leading-relaxed text-faint">
      {m.account_nothing_on({}, { locale })}
      {computerName}
      {m.account_is_unlocked_until_pro_is_active({}, { locale })}
    </p>
  );
}
