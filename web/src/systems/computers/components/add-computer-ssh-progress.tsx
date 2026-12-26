import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { CheckCircle2, Sparkles, TriangleAlert } from "@compozy/ui/icons";

import { ActionResultBanner, Alert, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import type { AddComputerLiveController } from "../hooks/use-live-add-computer";
import { buildLiveSshSetupSteps } from "../lib/ssh-setup-view";
import type { AddComputerSshStage } from "../lib/computer-setup-types";
import { AddComputerHostKeyCard, AddComputerSecretCard } from "./add-computer-ssh-prompt";
import { ComputerPlatformIcon } from "./computer-platform-icon";
import { StepProgressList } from "./step-progress-list";

export interface AddComputerSshProgressViewProps {
  sshStage: AddComputerSshStage;
  hostLabel: string;
  targetAddress: string;
  accountEmail: string;
  live: AddComputerLiveController;
  onSwitchToCommand: () => void;
  onRequestCancel: () => void;
}

function renderTrustPrompt({
  hostLabel,
  live,
}: Pick<AddComputerSshProgressViewProps, "hostLabel" | "live">): ReactNode | undefined {
  if (live.hostKeyPrompt) {
    const prompt = live.hostKeyPrompt;
    return (
      <AddComputerHostKeyCard
        fingerprint={prompt.fingerprint}
        hostLabel={hostLabel}
        keyType={prompt.keyType}
        mode={prompt.mode}
        onDecline={prompt.mode === "trust" ? live.onDeclineHost : undefined}
        onTrust={prompt.mode === "trust" ? live.onTrustHost : undefined}
        pinEntry={prompt.pinEntry}
        previousFingerprint={prompt.previousFingerprint}
        recoveryCommand={prompt.recoveryCommand}
        target={prompt.target}
      />
    );
  }
  return undefined;
}

function renderSecretPrompt(
  locale: Locale,
  {
    sshStage,
    targetAddress,
    live,
    onRequestCancel,
  }: Pick<
    AddComputerSshProgressViewProps,
    "sshStage" | "targetAddress" | "live" | "onRequestCancel"
  >
): ReactNode | undefined {
  if (sshStage !== "password" && sshStage !== "agent_secret") return undefined;
  return (
    <AddComputerSecretCard
      agentSessionTitle={live.isAgentInitiated ? m.computers_agent_setup({}, { locale }) : null}
      countdownSeconds={live.secretCountdownSeconds}
      errorMessage={live.secretError}
      onCancel={onRequestCancel}
      onRetry={live.onRetrySetup}
      onSubmit={live.onSubmitSecret}
      target={targetAddress}
    />
  );
}

function SshDoneSummary({
  hostLabel,
  targetAddress,
}: {
  hostLabel: string;
  targetAddress: string;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-3">
      <ActionResultBanner
        description={m.computers_connected_via_ssh_target_address_sessions_you_start(
          { target_address: targetAddress, host_label: hostLabel },
          { locale }
        )}
        icon={CheckCircle2}
        title={m.computers_host_label_is_ready({ host_label: hostLabel }, { locale })}
        tone="success"
      />
    </div>
  );
}

const CHANGE_HOST_STAGES = new Set<AddComputerSshStage>([
  "failed",
  "host_key_changed",
  "unsupported",
]);

export function AddComputerSshProgressView({
  sshStage,
  hostLabel,
  targetAddress,
  accountEmail,
  live,
  onSwitchToCommand,
  onRequestCancel,
}: AddComputerSshProgressViewProps) {
  const locale = useLocale();

  const trustPromptNode = renderTrustPrompt({ hostLabel, live });
  const secretPromptNode = renderSecretPrompt(locale, {
    sshStage,
    targetAddress,
    live,
    onRequestCancel,
  });
  const planLimitPromptNode =
    sshStage === "plan_limit" ? (
      <Alert variant="warning">
        <Sparkles aria-hidden="true" />
        <AlertTitle>{m.computers_free_includes_1_remote_computer({}, { locale })}</AlertTitle>
        <AlertDescription>
          {m.computers_upgrade_to_pro_for_unlimited_computers_nothing_was({}, { locale })}
          {hostLabel}.
        </AlertDescription>
      </Alert>
    ) : undefined;
  const unsupportedPromptNode =
    sshStage === "unsupported" ? (
      <Alert variant="warning">
        <TriangleAlert aria-hidden="true" />
        <AlertTitle>
          {m.computers_link_this_computer_with_a_command_instead({}, { locale })}
        </AlertTitle>
        <AlertDescription className="flex flex-col gap-2">
          <span>
            {m.computers_windows_32_bit_and_freebsd_computers_connect_through({}, { locale })}{" "}
            <span className="font-mono text-mono-id text-fg">compozy remote link</span>.
          </span>
          <Button
            className="w-fit"
            onClick={onSwitchToCommand}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.computers_show_link_command({}, { locale })}
          </Button>
        </AlertDescription>
      </Alert>
    ) : undefined;

  const steps =
    live.setupStatus != null
      ? buildLiveSshSetupSteps(
          {
            status: live.setupStatus,
            hostLabel,
            targetAddress,
            accountEmail,
            trustPromptNode,
            secretPromptNode,
            planLimitPromptNode,
            unsupportedPromptNode,
          },
          locale
        )
      : null;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line-soft pb-3">
        <div className="flex min-w-0 items-center gap-2.5">
          <ComputerPlatformIcon platform="linux_x86_64" size="sm" tone="muted" />
          <div className="min-w-0">
            <p className="wrap-anywhere text-small-body font-medium text-fg-strong">{hostLabel}</p>
            <p className="wrap-anywhere select-text font-mono text-mono-id text-muted-foreground">
              {targetAddress}
            </p>
          </div>
        </div>
        {CHANGE_HOST_STAGES.has(sshStage) ? (
          <Button onClick={live.onBackToPicker} size="xs" type="button" variant="ghost">
            {m.computers_change_host({}, { locale })}
          </Button>
        ) : null}
      </div>

      {steps ? (
        <StepProgressList data-testid="add-computer-ssh-steps" steps={steps} />
      ) : (
        (trustPromptNode ?? secretPromptNode ?? planLimitPromptNode ?? unsupportedPromptNode)
      )}

      {sshStage === "done" ? (
        <SshDoneSummary hostLabel={hostLabel} targetAddress={targetAddress} />
      ) : null}
    </div>
  );
}
