import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, CheckCircle2, CircleAlert, MailIcon } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import type {
  CloudPageKind,
  SignInProvider,
} from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import { providerDisplayName } from "../lib/provider-display-name";
import {
  CloudPageChrome,
  SignInProviderButton,
  SignInVerificationCode,
  type CloudLegalLinkKind,
} from "./sign-in-provider-buttons";

export interface SignInCloudPageProps {
  kind: CloudPageKind;
  installationName: string;
  provider: SignInProvider;
  userCode: string;
  accountEmail: string;
  /** When `kind === "unsubscribe"`, toggles between confirmation (GET) and completed (POST). */
  unsubscribed?: boolean;
  onContinueProvider?: (provider: SignInProvider) => void;
  onConfirmUnsubscribe?: () => void;
  onOpenLegalLink?: (kind: CloudLegalLinkKind) => void;
  className?: string;
}

/**
 * Browser-hosted pages on `cloud.compozy.com` (`_uiux.md` U0, ADR-011):
 * - `/activate`: code confirmation + provider continuation
 * - `/activate/done`: sign-in completed, return to CompozyOS
 * - `/activate/error`: unverified provider email
 * - `/activate` (code used): already-redeemed device code
 * - `/email/unsubscribe`: confirmation page (GET shows button; POST applies change)
 */
export function SignInCloudPage({
  kind,
  installationName,
  provider,
  userCode,
  accountEmail,
  unsubscribed = false,
  onContinueProvider,
  onConfirmUnsubscribe,
  onOpenLegalLink,
  className,
}: SignInCloudPageProps) {
  const locale = useLocale();

  const providerLabel = providerDisplayName(provider);

  return (
    <CloudPageChrome
      className={className}
      dataCloudKind={kind}
      dataSlot="sign-in-cloud-page"
      maxWidthClass="max-w-[420px]"
      onOpenLegalLink={onOpenLegalLink}
    >
      {kind === "activate" ? (
        <>
          <div className="flex flex-col items-center gap-1.5 text-center">
            <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
              {m.account_sign_in_to_compozyos({}, { locale })}
            </h1>
            <p className="text-small-body text-muted-foreground">
              {m.account_signing_in_on({}, { locale })}
              <span className="font-medium text-fg">{installationName}</span>
            </p>
          </div>

          <SignInVerificationCode code={userCode} />

          <p className="text-center text-meta text-muted-foreground">
            {m.account_confirm_this_code_matches_what_compozyos_shows_on({}, { locale })}
          </p>

          <SignInProviderButton
            onClick={() => onContinueProvider?.(provider)}
            primary
            provider={provider}
          />
        </>
      ) : null}

      {kind === "signed_in" ? (
        <div className="flex flex-col items-center gap-3.5 py-2 text-center">
          <span
            aria-hidden="true"
            className="inline-flex size-11 items-center justify-center rounded-lg bg-success-tint text-success"
          >
            <CheckCircle2 className="size-5" />
          </span>
          <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
            {m.account_youre_signed_in_return_to_compozyos({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
            <span className="font-medium text-fg">{installationName}</span>
            {m.account_is_ready_for({}, { locale })}{" "}
            <span className="font-medium text-fg">{accountEmail}</span>
            {m.account_you_can_close_this_tab({}, { locale })}
          </p>
        </div>
      ) : null}

      {kind === "email_unverified" ? (
        <>
          <div className="flex flex-col items-center gap-3 text-center">
            <span
              aria-hidden="true"
              className="inline-flex size-11 items-center justify-center rounded-lg bg-warning-tint text-warning"
            >
              <AlertTriangle className="size-5" />
            </span>
            <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
              {m.account_email_verification_required({}, { locale })}
            </h1>
            <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
              {m.account_your({}, { locale })}
              {providerLabel}
              {m.account_account_has_no_verified_email_verify_one_and({}, { locale })}
            </p>
          </div>

          <SignInProviderButton
            onClick={() => onContinueProvider?.(provider)}
            provider={provider}
          />

          <p className="text-center text-meta text-subtle">
            {m.account_compozyos_is_still_waiting_on({}, { locale })}
            {installationName}.
          </p>
        </>
      ) : null}

      {kind === "code_used" ? (
        <>
          <div className="flex flex-col items-center gap-3 text-center">
            <span
              aria-hidden="true"
              className="inline-flex size-11 items-center justify-center rounded-lg bg-surface-2 text-subtle"
            >
              <CircleAlert className="size-5" />
            </span>
            <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
              {m.account_this_code_was_already_used({}, { locale })}
            </h1>
            <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
              {m.account_start_a_new_sign_in_from_compozyos_on({}, { locale })}{" "}
              <span className="font-medium text-fg">{installationName}</span>
              {m.account_to_get_a_fresh_code({}, { locale })}
            </p>
          </div>

          <SignInVerificationCode code={userCode} struck />
        </>
      ) : null}

      {kind === "unsubscribe" && !unsubscribed ? (
        <>
          <div className="flex flex-col items-center gap-3 text-center">
            <span
              aria-hidden="true"
              className="inline-flex size-11 items-center justify-center rounded-lg bg-surface-2 text-subtle"
            >
              <MailIcon className="size-5" />
            </span>
            <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
              {m.account_unsubscribe_from_news_and_offers({}, { locale })}
            </h1>
            <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
              {m.account_you_will_stop_receiving_product_news_tips_and({}, { locale })}{" "}
              <span className="font-medium text-fg">{accountEmail}</span>
              {m.account_account_and_security_emails_are_unaffected({}, { locale })}
            </p>
          </div>

          <Button
            className="w-full"
            onClick={onConfirmUnsubscribe}
            size="cta-lg"
            type="button"
            variant="default"
          >
            {m.account_unsubscribe({}, { locale })}
          </Button>
        </>
      ) : null}

      {kind === "unsubscribe" && unsubscribed ? (
        <div className="flex flex-col items-center gap-3.5 py-2 text-center">
          <span
            aria-hidden="true"
            className="inline-flex size-11 items-center justify-center rounded-lg bg-success-tint text-success"
          >
            <CheckCircle2 className="size-5" />
          </span>
          <h1 className="text-detail-h1 font-medium tracking-detail-h1 text-fg-strong text-balance">
            {m.account_youre_unsubscribed({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground text-pretty">
            {m.account_you_wont_get_product_news_and_offers_anymore({}, { locale })}{" "}
            <span className="font-medium text-fg">{accountEmail}</span>
            {m.account_you_can_turn_this_back_on_anytime_in({}, { locale })}
          </p>
        </div>
      ) : null}
    </CloudPageChrome>
  );
}
