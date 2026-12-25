import { useState } from "react";

import { toast } from "@compozy/ui";
import type { AddComputerDialogProps } from "@/systems/computers/components/add-computer-dialog";
import type { SshTargetDraft } from "@/systems/computers/components/add-computer-ssh-picker";
import type { AddComputerLiveController } from "@/systems/computers/hooks/use-live-add-computer";
import type {
  AddComputerMethod,
  AddComputerSshStage,
} from "@/systems/computers/lib/computer-setup-types";
import type { ComputerSetupStatusPayload } from "@/systems/computers/types";
import {
  SSH_HOST_TRUST_FIXTURE,
  SSH_HOST_KEY_CHANGED_FIXTURE,
  SSH_SECRET_PROMPT_FIXTURE,
  SSH_DOWNLOAD_FAILURE_FIXTURE,
  LINK_WITH_COMMAND_FIXTURE,
} from "@/systems/computers/mocks/remote-computers-fixtures-lane-b";

export interface DraftOptions {
  initialMethod?: AddComputerMethod;
  initialSshStage?: AddComputerSshStage;
  initialHostDraft?: SshTargetDraft;
  initialCommandDetected?: boolean;
  linkedCommitReached?: boolean;
}

function setupStatus(stage: AddComputerSshStage): ComputerSetupStatusPayload | null {
  const base = {
    setup_id: "preview",
    computer_id: null,
    step: "connect",
    prompt: null,
    error: null,
    state: "running",
  };
  switch (stage) {
    case "picker":
      return null;
    case "done":
      return { ...base, step: "forward", state: "done" };
    case "trust_host":
      return { ...base, state: "needs_input", prompt_kind: "trust_host" };
    case "host_key_changed":
      return {
        ...base,
        state: "failed",
        error: { code: "ssh_host_key_changed", error: "Host key changed" },
      };
    case "agent_secret":
    case "password":
      return { ...base, state: "needs_operator_secret" };
    case "plan_limit":
      return {
        ...base,
        step: "admit",
        state: "failed",
        error: { code: "plan_limit_reached", error: "" },
      };
    case "unsupported":
      return { ...base, state: "failed", error: { code: "ssh_unsupported_platform", error: "" } };
    case "failed":
      return {
        ...base,
        step: "install",
        state: "failed",
        error: {
          error: SSH_DOWNLOAD_FAILURE_FIXTURE.errorMessage,
          details: { last_line: SSH_DOWNLOAD_FAILURE_FIXTURE.outputLine },
        },
      };
    default:
      return { ...base, step: "install" };
  }
}

export function useDraftAddComputer({
  isFreePlan,
  sshSuggestions,
  initialMethod = "ssh",
  initialSshStage = "picker",
  initialHostDraft = { host: "staging-box", user: "deploy", port: "22", name: "staging-box" },
  initialCommandDetected = false,
  linkedCommitReached = false,
}: DraftOptions &
  Pick<AddComputerDialogProps, "isFreePlan" | "sshSuggestions">): AddComputerLiveController {
  const [method, setMethod] = useState(initialMethod);
  const [sshStage, setStage] = useState(initialSshStage);
  const [draft, setDraft] = useState(initialHostDraft);
  const [addedIds, setAddedIds] = useState<string[]>([]);
  const back = () => setStage("picker");
  const resume = () => setStage("running");
  const changed = SSH_HOST_KEY_CHANGED_FIXTURE;
  const trusted = SSH_HOST_TRUST_FIXTURE;
  return {
    method,
    setMethod,
    sshStage,
    draft,
    setDraft,
    addedIds,
    linkedCommitReached,
    detectedCommandComputer: initialCommandDetected
      ? LINK_WITH_COMMAND_FIXTURE.detectedComputer
      : null,
    setupStatus: setupStatus(sshStage),
    hostKeyPrompt:
      sshStage === "trust_host"
        ? { ...trusted, mode: "trust", pinEntry: trusted.alias }
        : sshStage === "host_key_changed"
          ? {
              ...changed,
              mode: "changed",
              fingerprint: changed.observedFingerprint,
              previousFingerprint: changed.pinnedFingerprint,
            }
          : null,
    secretCountdownSeconds: SSH_SECRET_PROMPT_FIXTURE.countdownSeconds,
    secretError: null,
    isAgentInitiated: sshStage === "agent_secret",
    onStartSsh: () => {
      const match = sshSuggestions.find(
        item => item.alias === draft.host || item.hostname === draft.host
      );
      setStage(match?.unsupportedPlatform ? "unsupported" : isFreePlan ? "plan_limit" : "running");
    },
    onTrustHost: resume,
    onDeclineHost: back,
    onRetrySetup: resume,
    onSubmitSecret: resume,
    onConfirmCancel: back,
    onAddAccountComputer: computer => setAddedIds(current => [...current, computer.id]),
    onBackToPicker: back,
    onRemoveLinked: () => toast.message("Remove " + draft.name),
  };
}
