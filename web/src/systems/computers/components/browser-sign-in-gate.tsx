import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import {
  ClockAlert,
  ExternalLink,
  Lock,
  LogIn,
  RefreshCw,
  ShieldAlert,
  ShieldOff,
  Smartphone,
  Sparkles,
  UserRound,
} from "@compozy/ui/icons";

import { Button, cn, Spinner, Surface } from "@compozy/ui";
import { GithubLogo, GoogleLogo } from "@compozy/ui/logos";

import { inlineMessage } from "@/lib/inline-message";
import { BrandStage } from "@/systems/account/components/brand-stage";

import type {
  AccountProvider,
  ComputerIconKind,
  ComputerPlatform,
} from "../mocks/remote-computers-fixtures";
import { ComputerPlatformIcon } from "./computer-platform-icon";
import { KeyFingerprint } from "./key-fingerprint";

export type BrowserSignInGateKind =
  | "sign_in"
  | "waiting_approval"
  | "approval_expired"
  | "not_approved"
  | "another_account"
  | "needs_pro"
  | "device_removed";

export interface BrowserSignInGateProps {
  kind: BrowserSignInGateKind;
  computerName: string;
  hostname: string;
  platform?: ComputerPlatform;
  iconKind?: ComputerIconKind;
  /** Shown on `waiting_approval` so the owner can match it on the desktop. */
  browserFingerprint?: string;
  /** Shown on `waiting_approval` (e.g. `iPhone (Safari)`). */
  deviceName?: string;
  /** Optional trusted admin device example for guidance copy. */
  trustedAdminDeviceName?: string;
  /** Shown on `another_account` so the owner sees which account is signed in. */
  signedInEmail?: string;
  /** Days remaining in the 7-day entitlement-only window (`needs_pro`). */
  graceDaysLeft?: number | null;
  /** Optional inline error detail (e.g. failed callback state check). */
  errorMessage?: string;
  onSignInProvider?: (provider: AccountProvider) => void;
  onPrimaryAction?: () => void;
  onSecondaryAction?: () => void;
  className?: string;
}

interface GateIconVisual {
  toneClass: string;
  glyph: React.ReactNode;
}

function renderGateIcon(kind: BrowserSignInGateKind): GateIconVisual {
  switch (kind) {
    case "sign_in":
      return {
        toneClass: "bg-surface-2 text-fg",
        glyph: <LogIn className="size-5" />,
      };
    case "waiting_approval":
      return {
        toneClass: "bg-warning-tint text-warning",
        glyph: <Smartphone className="size-5" />,
      };
    case "approval_expired":
      return {
        toneClass: "bg-warning-tint text-warning",
        glyph: <ClockAlert className="size-5" />,
      };
    case "not_approved":
      return {
        toneClass: "bg-destructive-tint text-destructive",
        glyph: <ShieldAlert className="size-5" />,
      };
    case "another_account":
      return {
        toneClass: "bg-surface-2 text-subtle",
        glyph: <UserRound className="size-5" />,
      };
    case "needs_pro":
      return {
        toneClass: "bg-brand-tint text-brand",
        glyph: <Sparkles className="size-5" />,
      };
    case "device_removed":
      return {
        toneClass: "bg-destructive-tint text-destructive",
        glyph: <ShieldOff className="size-5" />,
      };
  }
}

/**
 * Centered entry gate for a computer's hosted route (`https://<slug>.compozy.run`, U8).
 *
 * Sits on the brand art stage (`BrandStage`, like the cloud pages) with a centered max-w-[420px] card:
 * icon + one title + plain body + optional context block + actions, with no redundant status pills.
 */
export function BrowserSignInGate({
  kind,
  computerName,
  hostname,
  platform,
  iconKind = "desktop",
  browserFingerprint,
  deviceName: deviceNameProp,
  trustedAdminDeviceName,
  signedInEmail,
  graceDaysLeft,
  errorMessage,
  onSignInProvider,
  onPrimaryAction,
  onSecondaryAction,
  className,
}: BrowserSignInGateProps) {
  const locale = useLocale();
  const deviceName =
    deviceNameProp === undefined ? m.computers_this_browser({}, { locale }) : deviceNameProp;

  const iconVisual = renderGateIcon(kind);

  return (
    <BrandStage
      className={className}
      data-gate-kind={kind}
      dataSlot="browser-sign-in-gate"
      statement={m.computers_your_computers_reachable_from_anywhere({}, { locale })}
      visual="swarm"
    >
      <div className="flex min-w-0 w-full max-w-[420px] flex-col items-center gap-5 wrap-anywhere">
        <div className="flex max-w-full flex-col items-center">
          <div className="inline-flex max-w-full flex-wrap items-center justify-center gap-x-1.5 gap-y-0.5 rounded-lg border border-line bg-sunken px-2.5 py-1 text-eyebrow text-muted-foreground">
            <ComputerPlatformIcon
              className="size-4 bg-transparent"
              iconKind={iconKind}
              platform={platform}
              size="sm"
            />
            <span className="wrap-anywhere font-medium text-fg">{computerName}</span>
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
            <span className="wrap-anywhere select-text font-mono text-mono-id text-subtle">
              {hostname}
            </span>
          </div>
        </div>

        <Surface className="flex w-full flex-col gap-5 p-6" variant="card">
          <div className="flex flex-col items-center gap-3 text-center">
            <span
              aria-hidden="true"
              className={cn(
                "inline-flex size-11 items-center justify-center rounded-lg",
                iconVisual.toneClass
              )}
            >
              {iconVisual.glyph}
            </span>

            <BrowserGateMessage
              computerName={computerName}
              deviceName={deviceName}
              kind={kind}
              trustedAdminDeviceName={trustedAdminDeviceName}
            />
          </div>

          {kind === "waiting_approval" && browserFingerprint ? (
            <div className="flex flex-col gap-2">
              <KeyFingerprint
                columns={3}
                label={m.computers_device_name_fingerprint({ device_name: deviceName }, { locale })}
                layout="grid"
                value={browserFingerprint}
              />
              <p className="text-center text-eyebrow text-subtle">
                {m.computers_this_page_signs_in_on_its_own_once({}, { locale })}
              </p>
            </div>
          ) : null}

          {kind === "another_account" && signedInEmail ? (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line-soft bg-sunken px-3 py-2.5 text-small-body">
              <span className="text-subtle">{m.computers_signed_in_as({}, { locale })}</span>
              <span className="min-w-0 wrap-anywhere font-medium text-fg">{signedInEmail}</span>
            </div>
          ) : null}

          {kind === "needs_pro" && graceDaysLeft != null ? (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line-soft bg-sunken px-3 py-2.5 text-eyebrow text-muted-foreground">
              <span>{m.computers_hosted_address_reserved({}, { locale })}</span>
              <span className="font-medium text-fg tabular-nums">
                {(graceDaysLeft === 1 ? m.computers_day_one : m.computers_day_many)(
                  { count: graceDaysLeft.toLocaleString(locale) },
                  { locale }
                )}
              </span>
            </div>
          ) : null}

          {errorMessage ? (
            <div
              className="rounded-md border border-line bg-destructive-tint px-3 py-2 text-center text-small-body text-destructive"
              role="alert"
            >
              {errorMessage}
            </div>
          ) : null}

          <BrowserGateActions
            kind={kind}
            onPrimaryAction={onPrimaryAction}
            onSecondaryAction={onSecondaryAction}
            onSignInProvider={onSignInProvider}
          />
        </Surface>

        {kind === "sign_in" ? (
          <div className="flex items-center gap-1.5 text-eyebrow text-faint">
            <Lock aria-hidden="true" className="size-3 shrink-0" />
            <span>
              {m.computers_connected_directly_to({}, { locale })}
              {computerName}
            </span>
          </div>
        ) : null}
      </div>
    </BrandStage>
  );
}

function BrowserGateActions({
  kind,
  onSignInProvider,
  onPrimaryAction,
  onSecondaryAction,
}: Pick<
  BrowserSignInGateProps,
  "kind" | "onSignInProvider" | "onPrimaryAction" | "onSecondaryAction"
>) {
  const locale = useLocale();

  const signIn = (provider: AccountProvider) => {
    if (onSignInProvider) {
      onSignInProvider(provider);
    } else {
      onPrimaryAction?.();
    }
  };

  return (
    <div className="flex flex-col gap-2">
      {kind === "sign_in" ? (
        <>
          <Button
            className="w-full"
            onClick={() => signIn("google")}
            size="cta-lg"
            variant="secondary"
          >
            <GoogleLogo aria-hidden="true" className="size-4 shrink-0" />
            {m.computers_continue_with_google({}, { locale })}
          </Button>
          <Button
            className="w-full"
            onClick={() => signIn("github")}
            size="cta-lg"
            variant="secondary"
          >
            <GithubLogo className="size-4 shrink-0" />
            {m.computers_continue_with_github({}, { locale })}
          </Button>
        </>
      ) : null}

      {kind === "waiting_approval" ? (
        <Button className="w-full" onClick={onSecondaryAction} size="lg" variant="ghost">
          {m.computers_cancel_and_switch_account({}, { locale })}
        </Button>
      ) : null}

      {kind === "approval_expired" ? (
        <>
          <Button className="w-full" onClick={onPrimaryAction} size="cta-lg">
            <RefreshCw className="size-4" />
            {m.computers_request_approval_again({}, { locale })}
          </Button>
          <Button className="w-full" onClick={onSecondaryAction} size="lg" variant="ghost">
            {m.computers_sign_in_with_another_account({}, { locale })}
          </Button>
        </>
      ) : null}

      {kind === "not_approved" ? (
        <>
          <Button className="w-full" onClick={onPrimaryAction} size="cta-lg">
            {m.computers_try_again({}, { locale })}
          </Button>
          <Button className="w-full" onClick={onSecondaryAction} size="lg" variant="ghost">
            {m.computers_switch_account({}, { locale })}
          </Button>
        </>
      ) : null}

      {kind === "another_account" ? (
        <Button className="w-full" onClick={onPrimaryAction} size="cta-lg">
          {m.computers_sign_out_and_switch_account({}, { locale })}
        </Button>
      ) : null}

      {kind === "needs_pro" ? (
        <>
          <Button className="w-full" onClick={onPrimaryAction} size="cta-lg">
            {m.computers_upgrade_to_pro({}, { locale })}
            <ExternalLink className="size-3.5" />
          </Button>
          <Button className="w-full" onClick={onSecondaryAction} size="lg" variant="ghost">
            {m.computers_learn_more({}, { locale })}
          </Button>
        </>
      ) : null}

      {kind === "device_removed" ? (
        <Button className="w-full" onClick={onPrimaryAction} size="cta-lg">
          {m.computers_sign_in_again({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function BrowserGateMessage({
  kind,
  computerName,
  deviceName,
  trustedAdminDeviceName,
}: Pick<BrowserSignInGateProps, "kind" | "computerName"> & {
  deviceName: string;
  trustedAdminDeviceName?: string;
}) {
  const locale = useLocale();

  return (
    <>
      {kind === "sign_in" ? (
        <>
          <h1 className="text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            {m.computers_sign_in_to_compozyos({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            {m.computers_sign_in_with_your_compozyos_account_to_open({}, { locale })}{" "}
            <span className="font-medium text-fg">{computerName}</span>.
          </p>
        </>
      ) : null}

      {kind === "waiting_approval" ? (
        <>
          <h1 className="inline-flex items-center justify-center gap-2 text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            <Spinner aria-hidden="true" className="size-4 shrink-0 text-warning" />
            <span>
              {m.computers_waiting_for_approval_on({}, { locale })}
              {computerName}
            </span>
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            {inlineMessage(
              (device, computer, settings, admin, account) =>
                trustedAdminDeviceName
                  ? m.computers_approve_device_in_settings(
                      { device, computer, settings, admin, account },
                      { locale }
                    )
                  : m.computers_approve_device_on_trusted_device(
                      { device, computer, settings, account },
                      { locale }
                    ),
              <span className="font-medium text-fg">{deviceName}</span>,
              <span className="font-medium text-fg">{computerName}</span>,
              <span className="font-medium text-fg">
                {m.computers_settings_computers({}, { locale })}
              </span>,
              <span className="font-medium text-fg">{trustedAdminDeviceName}</span>,
              <span className="font-medium text-fg">
                {m.computers_settings_account({}, { locale })}
              </span>
            )}
          </p>
        </>
      ) : null}

      {kind === "approval_expired" ? (
        <>
          <h1 className="text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            {m.computers_approval_request_expired({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            {m.computers_approval_request_expired_try_again_requests_time_out({}, { locale })}
            <span className="font-medium text-fg">{computerName}</span>.
          </p>
        </>
      ) : null}

      {kind === "not_approved" ? (
        <>
          <h1 className="text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            {computerName}
            {m.computers_didnt_approve_this_device({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            {inlineMessage(
              computer => m.computers_approval_refused({ computer }, { locale }),
              <span className="font-medium text-fg">{computerName}</span>
            )}
          </p>
        </>
      ) : null}

      {kind === "another_account" ? (
        <>
          <h1 className="text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            {m.computers_this_computer_belongs_to_another_account({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            <span className="font-medium text-fg">{computerName}</span>
            {m.computers_is_linked_to_a_different_compozyos_account_sign({}, { locale })}
          </p>
        </>
      ) : null}

      {kind === "needs_pro" ? (
        <>
          <h1 className="text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            {m.computers_this_computers_hosted_route_needs_pro({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            {m.computers_your_pro_plan_ended_so_browser_access_to({}, { locale })}{" "}
            <span className="font-medium text-fg">{computerName}</span>
            {m.computers_is_paused_agents_on({}, { locale })}{" "}
            <span className="font-medium text-fg">{computerName}</span>
            {m.computers_keep_running_and_local_or_ssh_access_is({}, { locale })}
          </p>
        </>
      ) : null}

      {kind === "device_removed" ? (
        <>
          <h1 className="text-empty-h1 font-medium tracking-empty-h1 text-fg-strong">
            {m.computers_this_device_was_removed_from_your_account({}, { locale })}
          </h1>
          <p className="text-small-body leading-relaxed text-muted-foreground">
            {m.computers_open_streams_on_this_browser_were_closed_sign({}, { locale })}
            <span className="font-medium text-fg">{computerName}</span>.
          </p>
        </>
      ) : null}
    </>
  );
}
