import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import {
  ArrowLeft,
  CircleAlert,
  ClockAlert,
  ExternalLink,
  KeyRound,
  ShieldOff,
  Unplug,
  WifiOff,
} from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  Button,
  Checkbox,
  cn,
  CodeBlock,
  Spinner,
  Surface,
} from "@compozy/ui";

import {
  SIGN_IN_CLI_LOGIN_COMMAND,
  type SignInNoticeFixture,
  type SignInProvider,
  type SignInWaitingAttemptFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import {
  COMPOZY_PRIVACY_URL,
  COMPOZY_SUPPORT_MAILTO,
  COMPOZY_TERMS_URL,
  COMPOZY_WHY_SIGN_IN_URL,
} from "../lib/account-view";
import { providerDisplayName } from "../lib/provider-display-name";
import type { ExtendedSignInNoticeKind, ResolvedSignInNotice } from "../lib/sign-in-gate";
import { BrandStage } from "./brand-stage";
import { SignInProviderButton, SignInVerificationCode } from "./sign-in-provider-buttons";

const PROVIDERS: readonly SignInProvider[] = ["google", "github"];

export interface SignInScreenProps {
  title: string;
  subtitle?: string;
  notice?: SignInNoticeFixture | ResolvedSignInNotice;
  waiting?: SignInWaitingAttemptFixture;
  buttonsDisabled?: boolean;
  /** Account-token installation whose token was revoked: shows CLI hint without provider buttons. */
  tokenRevoked?: boolean;
  cliHintCommand?: string;
  marketingOptIn?: boolean;
  autoFocusFirstProvider?: boolean;
  isUnlinking?: boolean;
  isRetrying?: boolean;
  onMarketingOptInChange?: (checked: boolean) => void;
  onSelectProvider?: (provider: SignInProvider) => void;
  onReopenBrowser?: (attempt: SignInWaitingAttemptFixture) => void;
  onCancelWaiting?: () => void;
  onRetryConnection?: () => void;
  onUnlinkInstallation?: () => void;
  /** Shown while the daemon is inside a grace window so the person can return to the app. */
  onBackToApp?: () => void;
  onOpenLegalLink?: (kind: "terms" | "privacy") => void;
  className?: string;
}

function noticeVariant(kind: ExtendedSignInNoticeKind): "default" | "warning" {
  return kind === "cancelled" ? "default" : "warning";
}

function NoticeIcon({ kind }: { kind: ExtendedSignInNoticeKind }) {
  switch (kind) {
    case "cloud_unreachable":
      return <WifiOff aria-hidden="true" />;
    case "reauth":
    case "suspended":
      return <ShieldOff aria-hidden="true" />;
    case "token_revoked":
      return <KeyRound aria-hidden="true" />;
    case "linked_other_account":
      return <Unplug aria-hidden="true" />;
    case "timed_out":
    case "rate_limited":
    case "account_deleting":
      return <ClockAlert aria-hidden="true" />;
    case "cancelled":
      return <CircleAlert aria-hidden="true" />;
  }
}

interface WaitingPanelProps {
  attempt: SignInWaitingAttemptFixture;
  onReopenBrowser?: (attempt: SignInWaitingAttemptFixture) => void;
  onCancelWaiting?: () => void;
}

function SignInWaitingPanel({ attempt, onReopenBrowser, onCancelWaiting }: WaitingPanelProps) {
  const locale = useLocale();

  return (
    <Surface
      className="@container/waiting flex flex-col gap-3.5 p-4"
      data-slot="sign-in-waiting-panel"
      variant="card"
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <Spinner aria-hidden="true" className="size-4 shrink-0 text-fg-2" />
        <span className="wrap-anywhere text-item-title font-medium text-fg-strong">
          {m.account_continue_in_your_browser_with({}, { locale })}
          {providerDisplayName(attempt.provider)}
        </span>
      </div>

      <SignInVerificationCode code={attempt.userCode} copyable />

      <p className="text-center text-meta text-muted-foreground">
        {m.account_check_that_your_browser_shows_the_same_code({}, { locale })}
      </p>

      <div className="grid grid-cols-1 gap-2 pt-0.5 @2xs/waiting:grid-cols-2">
        <Button
          className="w-full"
          onClick={() => onReopenBrowser?.(attempt)}
          size="default"
          type="button"
          variant="secondary"
        >
          <span>{m.account_reopen_browser({}, { locale })}</span>
          <ExternalLink aria-hidden="true" className="size-3.5" />
        </Button>
        <Button
          className="w-full"
          onClick={onCancelWaiting}
          size="default"
          type="button"
          variant="secondary"
        >
          {m.account_cancel({}, { locale })}
        </Button>
      </div>
    </Surface>
  );
}

/**
 * Full-window sign-in gate (`_uiux.md` U0, ADR-011).
 *
 * Brand art panel beside a centered column on the app window (no rail, no sidebar, no palette).
 * Stays locked to `max-w-[380px]` at laptop (1396 px) and wide (2084 px+) widths.
 */
export function SignInScreen({
  title,
  subtitle,
  notice,
  waiting,
  buttonsDisabled = false,
  tokenRevoked = false,
  cliHintCommand = SIGN_IN_CLI_LOGIN_COMMAND,
  marketingOptIn = false,
  autoFocusFirstProvider = false,
  isUnlinking = false,
  isRetrying = false,
  onMarketingOptInChange,
  onSelectProvider,
  onReopenBrowser,
  onCancelWaiting,
  onRetryConnection,
  onUnlinkInstallation,
  onBackToApp,
  onOpenLegalLink,
  className,
}: SignInScreenProps) {
  const locale = useLocale();

  const consentId = useId();

  return (
    <BrandStage
      className={className}
      contentClassName="pb-12"
      dataSlot="sign-in-screen"
      statement={m.account_your_agents_on_all_your_computers({}, { locale })}
      visual="swarm"
    >
      <p aria-live="polite" className="sr-only" role="status">
        {waiting ? m.account_waiting_for_sign_in_in_your_browser({}, { locale }) : ""}
      </p>

      <div className="flex w-full max-w-[380px] flex-col">
        {onBackToApp ? (
          <div className="mb-4 flex justify-start">
            <Button onClick={onBackToApp} size="sm" type="button" variant="ghost">
              <ArrowLeft aria-hidden="true" className="size-3.5" />
              {m.account_back({}, { locale })}
            </Button>
          </div>
        ) : null}

        <div className="flex flex-col items-center text-center">
          <h1 className="text-display-2xl font-medium tracking-detail-h1 text-fg-strong text-balance">
            {title}
          </h1>
          {subtitle ? (
            <p className="mt-2 max-w-[34ch] text-body text-muted-foreground text-pretty">
              {subtitle}
            </p>
          ) : null}
        </div>

        {notice ? (
          <SignInNotice
            isRetrying={isRetrying}
            isUnlinking={isUnlinking}
            notice={notice}
            onRetryConnection={onRetryConnection}
            onUnlinkInstallation={onUnlinkInstallation}
          />
        ) : null}

        {tokenRevoked ? (
          <Surface
            className="mt-6 flex flex-col gap-3 p-4"
            data-slot="sign-in-token-hint"
            variant="card"
          >
            <p className="text-small-body leading-relaxed text-muted-foreground">
              {m.account_restart_compozyos_with_a_new({}, { locale })}{" "}
              <code className="font-mono text-meta text-fg">COMPOZY_ACCOUNT_TOKEN</code>
              {m.account_or_sign_in_interactively_from_your_terminal({}, { locale })}
            </p>
            <CodeBlock
              code={cliHintCommand}
              copyable
              density="compact"
              language="bash"
              showPrompt
            />
          </Surface>
        ) : (
          <>
            <div className="mt-7 flex flex-col gap-2.5" data-slot="sign-in-actions">
              {PROVIDERS.map((provider, index) => {
                if (waiting && waiting.provider === provider) {
                  return (
                    <SignInWaitingPanel
                      attempt={waiting}
                      key={provider}
                      onCancelWaiting={onCancelWaiting}
                      onReopenBrowser={onReopenBrowser}
                    />
                  );
                }

                return (
                  <SignInProviderButton
                    autoFocus={autoFocusFirstProvider && index === 0 && !waiting}
                    disabled={buttonsDisabled}
                    key={provider}
                    onClick={() => onSelectProvider?.(provider)}
                    provider={provider}
                  />
                );
              })}
            </div>

            <div className="mt-6 flex justify-center">
              <label
                className={cn(
                  "inline-flex items-center gap-2.5 text-small-body text-muted-foreground select-none",
                  buttonsDisabled ? "cursor-not-allowed opacity-60" : "cursor-pointer hover:text-fg"
                )}
                htmlFor={consentId}
              >
                <Checkbox
                  checked={marketingOptIn}
                  disabled={buttonsDisabled}
                  id={consentId}
                  onCheckedChange={next => onMarketingOptInChange?.(Boolean(next))}
                />
                <span>{m.account_email_me_product_news_and_offers({}, { locale })}</span>
              </label>
            </div>

            <p className="mt-6 text-center text-meta leading-relaxed text-subtle">
              {m.account_by_continuing_you_agree_to_the({}, { locale })}{" "}
              <a
                className="text-fg-2 underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg"
                href={COMPOZY_TERMS_URL}
                onClick={event => {
                  if (onOpenLegalLink) {
                    event.preventDefault();
                    onOpenLegalLink("terms");
                  }
                }}
                rel="noreferrer"
                target="_blank"
              >
                {m.account_terms({}, { locale })}
              </a>{" "}
              {m.account_and({}, { locale })}{" "}
              <a
                className="text-fg-2 underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg"
                href={COMPOZY_PRIVACY_URL}
                onClick={event => {
                  if (onOpenLegalLink) {
                    event.preventDefault();
                    onOpenLegalLink("privacy");
                  }
                }}
                rel="noreferrer"
                target="_blank"
              >
                {m.account_privacy_policy({}, { locale })}
              </a>
              .
            </p>

            <div className="mt-3 flex justify-center">
              <a
                className="inline-flex min-h-8 items-center gap-1 rounded-xs text-meta text-muted-foreground transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
                href={COMPOZY_WHY_SIGN_IN_URL}
                rel="noreferrer"
                target="_blank"
              >
                <span>{m.account_why_sign_in({}, { locale })}</span>
                <ExternalLink aria-hidden="true" className="size-3" />
              </a>
            </div>
          </>
        )}
      </div>
    </BrandStage>
  );
}

type SignInNoticeProps = Pick<
  SignInScreenProps,
  "isRetrying" | "isUnlinking" | "onRetryConnection" | "onUnlinkInstallation"
> & {
  notice: NonNullable<SignInScreenProps["notice"]>;
};

function SignInNotice({
  notice,
  isRetrying,
  isUnlinking,
  onRetryConnection,
  onUnlinkInstallation,
}: SignInNoticeProps) {
  const locale = useLocale();

  const showSupportLink =
    notice.kind === "suspended" || Boolean("showSupportLink" in notice && notice.showSupportLink);

  return (
    <Alert
      className="mt-6"
      data-notice-kind={notice.kind}
      data-testid="sign-in-notice"
      variant={noticeVariant(notice.kind)}
    >
      <NoticeIcon kind={notice.kind} />
      <AlertDescription className="text-fg">
        {notice.kind !== "suspended" && <p>{notice.message}</p>}
        {showSupportLink && (
          <p>
            {m.account_contact({}, { locale })}{" "}
            <a
              className="font-medium underline decoration-line-strong underline-offset-3 hover:text-fg-strong"
              href={COMPOZY_SUPPORT_MAILTO}
            >
              support@compozy.com
            </a>
            .
          </p>
        )}
      </AlertDescription>
      <SignInNoticeActions
        isRetrying={isRetrying}
        isUnlinking={isUnlinking}
        notice={notice}
        onRetryConnection={onRetryConnection}
        onUnlinkInstallation={onUnlinkInstallation}
      />
    </Alert>
  );
}

function SignInNoticeActions({
  notice,
  isRetrying,
  isUnlinking,
  onRetryConnection,
  onUnlinkInstallation,
}: SignInNoticeProps) {
  const locale = useLocale();

  const showUnlinkAction =
    notice.kind === "linked_other_account" ||
    Boolean("showUnlinkAction" in notice && notice.showUnlinkAction);
  if (!notice.retryable && !showUnlinkAction) return null;

  return (
    <AlertActions className="justify-start pt-0.5">
      {notice.retryable && (
        <Button
          disabled={isRetrying}
          onClick={onRetryConnection}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.account_try_again({}, { locale })}
        </Button>
      )}
      {showUnlinkAction && onUnlinkInstallation && (
        <Button
          disabled={isUnlinking}
          onClick={onUnlinkInstallation}
          size="sm"
          type="button"
          variant="outline"
        >
          {m.account_unlink({}, { locale })}
        </Button>
      )}
    </AlertActions>
  );
}
