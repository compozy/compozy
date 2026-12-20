import { type Locale } from "@compozy/i18n";
import { computerInlineMessage } from "./computer-inline-message";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { CheckCircle2, ExternalLink, RefreshCw, Terminal, TriangleAlert } from "@compozy/ui/icons";

import {
  ActionResultBanner,
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  CodeBlock,
  CopyIconButton,
  ListingRow,
  SkeletonRows,
  StatusCard,
  toast,
} from "@compozy/ui";

import { ProviderLogo } from "@/systems/settings/components/provider-logo";
import { ProviderStatusLabel } from "@/systems/settings/components/provider-status-label";

import { providerLoginCommand } from "../lib/provider-view";
import type {
  ComputerFixture,
  ComputerProviderAuthFixture,
} from "../mocks/remote-computers-fixtures";
import { buildSshUpdateSteps } from "../lib/computer-setup-steps";
import type { UpdateRunState } from "../mocks/remote-computers-fixtures-lane-b";
import { StepProgressList, type StepProgressItem } from "./step-progress-list";

const PROVIDER_STATUS_VIEW = (
  locale: Locale
): Record<
  ComputerProviderAuthFixture["status"],
  { label: string; tone: "success" | "warning" | "neutral" }
> => ({
  ready: {
    get label() {
      return m.computers_ready({}, { locale });
    },
    tone: "success",
  },
  signed_out: {
    get label() {
      return m.computers_signed_out({}, { locale });
    },
    tone: "warning",
  },
  not_installed: {
    get label() {
      return m.computers_not_installed({}, { locale });
    },
    tone: "neutral",
  },
});

export interface ComputerDetailsProvidersTabProps {
  computerName: string;
  providers: readonly ComputerProviderAuthFixture[];
  /** Optional provider id already showing the inline remote sign-in terminal preview. */
  initialSignInProviderId?: ComputerProviderAuthFixture["id"] | null;
  providersLoading?: boolean;
  providersError?: Error | null;
  onRetryProviders?: () => void;
  /** False hides `Sign in on <name>` when this device lacks `terminal:operate`. */
  canOperateTerminal?: boolean;
  signingInProviderId?: string | null;
  /** Launches a live remote terminal on `<computer>` running the provider's login command. */
  onSignInProvider?: (provider: ComputerProviderAuthFixture, command: string) => void;
}

/** Provider sign-in readiness scoped to `<name>` with `Sign in on <name>` remote terminal launch (US-013). */
export function ComputerDetailsProvidersTab({
  computerName,
  providers,
  initialSignInProviderId = null,
  providersLoading = false,
  providersError = null,
  onRetryProviders,
  canOperateTerminal = true,
  signingInProviderId = null,
  onSignInProvider,
}: ComputerDetailsProvidersTabProps) {
  const locale = useLocale();

  const [activeSignInId, setActiveSignInId] = useState<ComputerProviderAuthFixture["id"] | null>(
    initialSignInProviderId
  );

  const activeProvider = providers.find(item => item.id === activeSignInId) ?? null;

  const triggerSignIn = (provider: ComputerProviderAuthFixture) => {
    const command = providerLoginCommand(provider);
    if (onSignInProvider) {
      onSignInProvider(provider, command);
      return;
    }
    setActiveSignInId(provider.id);
  };

  return (
    <div className="flex flex-col gap-4" data-slot="computer-details-providers-tab">
      <p className="text-small-body text-muted-foreground">
        {m.computers_provider_logins_stay_on({}, { locale })}
        <span className="font-medium text-fg">{computerName}</span>
        {m.computers_and_are_never_copied_to_this_computer({}, { locale })}
      </p>

      {providersLoading && providers.length === 0 ? (
        <div
          aria-busy="true"
          className="rounded-lg border border-line bg-card p-3"
          data-testid="computer-providers-loading"
        >
          <SkeletonRows count={3} />
        </div>
      ) : providersError && providers.length === 0 ? (
        <Alert data-testid="computer-providers-error" variant="default">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>
            {m.computers_couldnt_load_providers_on({}, { locale })}
            {computerName}
          </AlertTitle>
          <AlertDescription className="flex flex-col gap-2">
            <span>{providersError.message}</span>
            {onRetryProviders ? (
              <div>
                <Button onClick={onRetryProviders} size="xs" type="button" variant="secondary">
                  <RefreshCw aria-hidden="true" />
                  {m.computers_retry({}, { locale })}
                </Button>
              </div>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : providers.length === 0 ? (
        <div className="rounded-lg border border-line bg-card px-4 py-4 text-small-body text-muted-foreground">
          {m.computers_provider_sign_in_status_on({}, { locale })}
          <span className="font-medium text-fg">{computerName}</span>
          {m.computers_is_managed_on_that_computer({}, { locale })}
        </div>
      ) : (
        <div className="overflow-hidden rounded-lg border border-line bg-card">
          {providers.map(provider => {
            const view = PROVIDER_STATUS_VIEW(locale)[provider.status];
            const isSigningIn = signingInProviderId === provider.id;
            return (
              <ListingRow
                className="min-h-14 border-b border-line-soft py-3 last:border-b-0"
                data-provider-id={provider.id}
                interactive={false}
                key={provider.id}
              >
                <ListingRow.Icon>
                  <ProviderLogo provider={provider.id} />
                </ListingRow.Icon>
                <ListingRow.Main>
                  <ListingRow.Name>
                    <ListingRow.Title>{provider.name}</ListingRow.Title>
                    <ProviderStatusLabel label={view.label} tone={view.tone} />
                  </ListingRow.Name>
                  <ListingRow.Meta className="mt-1">
                    {provider.status === "ready" ? (
                      <span>
                        {m.computers_signed_in_as_9({}, { locale })}
                        {provider.accountLabel ?? m.computers_your_account({}, { locale })}
                      </span>
                    ) : provider.status === "signed_out" ? (
                      <span className="text-warning">
                        {canOperateTerminal
                          ? m.computers_sessions_using_name_fail_until_signed_in_on(
                              { name: provider.name, computer_name: computerName },
                              { locale }
                            )
                          : m.computers_turn_on_terminals_permission_on_computer_name_to(
                              { computer_name: computerName },
                              { locale }
                            )}
                      </span>
                    ) : (
                      <span>
                        {m.computers_cli_not_found_on({}, { locale })}
                        {computerName}
                      </span>
                    )}
                  </ListingRow.Meta>
                </ListingRow.Main>
                <ListingRow.Trail>
                  {provider.status === "signed_out" && canOperateTerminal ? (
                    <Button
                      disabled={isSigningIn}
                      onClick={() => triggerSignIn(provider)}
                      size="sm"
                      type="button"
                      variant="secondary"
                    >
                      <Terminal aria-hidden="true" />
                      {m.computers_sign_in_on({}, { locale })}
                      {computerName}
                    </Button>
                  ) : provider.status === "ready" && canOperateTerminal ? (
                    <Button
                      disabled={isSigningIn}
                      onClick={() => triggerSignIn(provider)}
                      size="xs"
                      type="button"
                      variant="ghost"
                    >
                      {m.computers_reconnect({}, { locale })}
                    </Button>
                  ) : null}
                </ListingRow.Trail>
              </ListingRow>
            );
          })}
        </div>
      )}

      {activeProvider && !onSignInProvider ? (
        <StatusCard
          className="border border-line bg-sunken/70 p-3.5 shadow-none"
          data-slot="remote-provider-signin-terminal"
          tone="neutral"
        >
          <StatusCard.Header
            label={m.computers_remote_terminal_on_computer_name(
              { computer_name: computerName },
              { locale }
            )}
          >
            <Button
              className="ml-auto"
              onClick={() => setActiveSignInId(null)}
              size="xs"
              type="button"
              variant="ghost"
            >
              {m.computers_close({}, { locale })}
            </Button>
          </StatusCard.Header>
          <StatusCard.Body className="flex flex-col gap-2.5">
            <CodeBlock
              code={m.computers_sign_in_example(
                {
                  command: providerLoginCommand(activeProvider),
                  url: "https://auth.openai.com/device?code=K7M2-9QP4",
                  computer: computerName,
                },
                { locale }
              )}
              copyable={false}
              density="compact"
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button
                onClick={() =>
                  toast.message(m.computers_opened_sign_in_link_in_your_browser({}, { locale }))
                }
                size="xs"
                type="button"
                variant="secondary"
              >
                <ExternalLink aria-hidden="true" />
                {m.computers_open_browser({}, { locale })}
              </Button>
              <CopyIconButton
                copiedLabel={m.computers_sign_in_link_copied({}, { locale })}
                copiedToastLabel={m.computers_sign_in_link_copied({}, { locale })}
                copyLabel={m.computers_copy_sign_in_link({}, { locale })}
                value="https://auth.openai.com/device?code=K7M2-9QP4"
              />
            </div>
          </StatusCard.Body>
        </StatusCard>
      ) : null}
    </div>
  );
}

export interface ComputerDetailsUpdateTabProps {
  computer: ComputerFixture;
  initialUpdateState?: UpdateRunState;
  liveUpdateState?: UpdateRunState;
  liveUpdateSteps?: readonly StepProgressItem[];
  onStartUpdate?: () => void;
  onCheckVersion?: () => void;
}

/**
 * Update tab shown ONLY when `computer.status === "incompatible"` (`_uiux.md` U7, US-018):
 * - SSH computers: one-click `Update <name>` with verified release step progress
 * - Non-SSH computers: copyable `compozy update` command + `Check version again`
 */
export function ComputerDetailsUpdateTab({
  computer,
  initialUpdateState = "idle",
  liveUpdateState,
  liveUpdateSteps,
  onStartUpdate,
  onCheckVersion,
}: ComputerDetailsUpdateTabProps) {
  const locale = useLocale();

  const [localUpdateState, setLocalUpdateState] = useState<UpdateRunState>(initialUpdateState);
  const updateState = liveUpdateState ?? localUpdateState;
  const steps = liveUpdateSteps ?? buildSshUpdateSteps(updateState, computer.name, locale);

  if (computer.originKind !== "ssh") {
    return (
      <div className="flex flex-col gap-4" data-slot="computer-details-update-tab">
        <StatusCard className="border border-line bg-sunken/70 p-3.5 shadow-none" tone="warning">
          <StatusCard.Header
            label={m.computers_name_runs_compozyos_version(
              { name: computer.name, version: computer.version },
              { locale }
            )}
          />
          <StatusCard.Body>
            {m.computers_this_app_requires_a_compatible_compozyos_version_one({}, { locale })}{" "}
            <span className="font-medium text-fg">{computer.name}</span>
            {m.computers_instead_9({}, { locale })}
          </StatusCard.Body>
        </StatusCard>

        <CodeBlock code="compozy update" copyable density="compact" language="bash" showPrompt />

        <div className="flex items-center gap-2">
          <Button
            onClick={() => {
              onCheckVersion?.();
              toast.message(
                m.computers_checking_version_on_name({ name: computer.name }, { locale })
              );
            }}
            size="sm"
            type="button"
            variant="secondary"
          >
            <RefreshCw aria-hidden="true" />
            {m.computers_check_version_again({}, { locale })}
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4" data-slot="computer-details-update-tab">
      <StatusCard
        className="border border-line bg-sunken/70 p-3.5 shadow-none"
        tone={updateState === "done" ? "success" : "warning"}
      >
        <StatusCard.Header
          label={
            updateState === "done"
              ? m.computers_name_updated({ name: computer.name }, { locale })
              : m.computers_name_runs_compozyos_version(
                  { name: computer.name, version: computer.version },
                  { locale }
                )
          }
        />
        <StatusCard.Body>
          {updateState === "done"
            ? m.computers_service_restarted_and_reconnected_your_running_work_stays({}, { locale })
            : m.computers_compozyos_verifies_the_release_signature_on_this_computer({}, { locale })}
        </StatusCard.Body>
        {updateState === "idle" || updateState === "provenance_failed" ? (
          <StatusCard.Footer>
            <Button
              onClick={() => {
                if (onStartUpdate) {
                  onStartUpdate();
                } else {
                  setLocalUpdateState("running");
                  toast.message(m.computers_updating_name({ name: computer.name }, { locale }));
                }
              }}
              size="sm"
              type="button"
            >
              <RefreshCw aria-hidden="true" />
              {m.computers_update_9({}, { locale })}
              {computer.name}
            </Button>
          </StatusCard.Footer>
        ) : null}
      </StatusCard>

      {updateState !== "idle" ? <StepProgressList steps={steps} /> : null}

      {updateState === "done" ? (
        <ActionResultBanner
          description={m.computers_name_is_now_connected({ name: computer.name }, { locale })}
          icon={CheckCircle2}
          title={m.computers_update_complete({}, { locale })}
          tone="success"
        />
      ) : null}

      {updateState === "provenance_failed" ? (
        <Alert variant="destructive">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>
            {m.computers_couldnt_verify_this_compozyos_release({}, { locale })}
          </AlertTitle>
          <AlertDescription>
            {m.computers_provenance_unverified({ computer: computer.name }, { locale })}{" "}
            {computerInlineMessage(
              releases => m.computers_check_releases({ releases }, { locale }),
              <a
                className="font-medium underline underline-offset-3"
                href="https://github.com/compozy/compozy/releases"
                rel="noreferrer"
                target="_blank"
              >
                {m.computers_compozyos_releases_on_github({}, { locale })}
              </a>
            )}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}
