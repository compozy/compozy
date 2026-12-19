import * as m from "@compozy/i18n/messages/computers";

import type { StepProgressItem } from "../components/step-progress-list";
import { OWNER_EMAIL, type ComputerFixture } from "../mocks/remote-computers-fixtures";
import {
  SSH_DOWNLOAD_FAILURE_FIXTURE,
  type AddComputerSshStage,
  type UpdateRunState,
} from "../mocks/remote-computers-fixtures-lane-b";

export interface BuildSshSetupStepsOptions {
  stage: AddComputerSshStage;
  hostLabel?: string;
  targetAddress?: string;
  useExistingInstall?: boolean;
  trustPromptNode?: StepProgressItem["prompt"];
  secretPromptNode?: StepProgressItem["prompt"];
  planLimitPromptNode?: StepProgressItem["prompt"];
  unsupportedPromptNode?: StepProgressItem["prompt"];
  retryAction?: StepProgressItem["action"];
}

/**
 * Builds the canonical 7-step SSH setup sequence (`admit, verify, connect,
 * install, service, link, forward`) in product language (`_uiux.md` U2).
 */
export function buildSshSetupSteps({
  stage,
  hostLabel = "staging-box",
  targetAddress = "deploy@10.0.0.71",
  useExistingInstall = false,
  trustPromptNode,
  secretPromptNode,
  planLimitPromptNode,
  unsupportedPromptNode,
  retryAction,
}: BuildSshSetupStepsOptions): StepProgressItem[] {
  const installTitle = useExistingInstall
    ? m.computers_ssh_use_version()
    : m.computers_ssh_install_version();

  if (stage === "plan_limit") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan(),
        status: "failed",
        detail: m.computers_ssh_free_limit(),
        caption: m.computers_ssh_free_upgrade(),
        prompt: planLimitPromptNode,
      },
      { id: "verify", title: m.computers_ssh_verify_release(), status: "pending" },
      { id: "connect", title: m.computers_ssh_connect(), status: "pending" },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service(), status: "pending" },
      { id: "link", title: m.computers_ssh_link(), status: "pending" },
      { id: "forward", title: m.computers_ssh_open(), status: "pending" },
    ];
  }

  if (stage === "trust_host" || stage === "host_key_changed") {
    const isChanged = stage === "host_key_changed";
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan(),
        status: "done",
        detail: m.computers_ssh_unlimited(),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release(),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect(),
        status: isChanged ? "failed" : "needs_input",
        detail: targetAddress,
        caption: isChanged ? undefined : m.computers_ssh_verify_host(),
        prompt: trustPromptNode,
      },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service(), status: "pending" },
      { id: "link", title: m.computers_ssh_link(), status: "pending" },
      { id: "forward", title: m.computers_ssh_open(), status: "pending" },
    ];
  }

  if (stage === "password" || stage === "agent_secret") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan(),
        status: "done",
        detail: m.computers_ssh_unlimited(),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release(),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect(),
        status: "needs_input",
        detail: targetAddress,
        caption: m.computers_ssh_asked({ host: hostLabel }),
        prompt: secretPromptNode,
      },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service(), status: "pending" },
      { id: "link", title: m.computers_ssh_link(), status: "pending" },
      { id: "forward", title: m.computers_ssh_open(), status: "pending" },
    ];
  }

  if (stage === "unsupported") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan(),
        status: "done",
        detail: m.computers_ssh_unlimited(),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release(),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect(),
        status: "failed",
        detail: "admin@10.0.0.99 · windows_x86_64",
        caption: m.computers_ssh_unsupported(),
        prompt: unsupportedPromptNode,
      },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service(), status: "pending" },
      { id: "link", title: m.computers_ssh_link(), status: "pending" },
      { id: "forward", title: m.computers_ssh_open(), status: "pending" },
    ];
  }

  if (stage === "failed") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan(),
        status: "done",
        detail: m.computers_ssh_unlimited(),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release(),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect(),
        status: "done",
        detail: `${targetAddress} · linux_x86_64`,
      },
      {
        id: "install",
        title: installTitle,
        status: "failed",
        caption: SSH_DOWNLOAD_FAILURE_FIXTURE.errorMessage,
        outputLine: SSH_DOWNLOAD_FAILURE_FIXTURE.outputLine,
        action: retryAction,
      },
      { id: "service", title: m.computers_ssh_start_service(), status: "pending" },
      { id: "link", title: m.computers_ssh_link(), status: "pending" },
      { id: "forward", title: m.computers_ssh_open(), status: "pending" },
    ];
  }

  if (stage === "done") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan(),
        status: "done",
        detail: m.computers_ssh_unlimited(),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release(),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect(),
        status: "done",
        detail: `${targetAddress} · linux_x86_64`,
      },
      { id: "install", title: installTitle, status: "done", detail: "v0.8.0" },
      {
        id: "service",
        title: m.computers_ssh_start_service(),
        status: "done",
        detail: "systemd --user",
      },
      { id: "link", title: m.computers_ssh_link(), status: "done", detail: OWNER_EMAIL },
      {
        id: "forward",
        title: m.computers_ssh_open(),
        status: "done",
        detail: `via SSH ${targetAddress}`,
      },
    ];
  }

  // `running` and `cancel_confirm`
  return [
    {
      id: "admit",
      title: m.computers_ssh_check_plan(),
      status: "done",
      detail: m.computers_ssh_unlimited(),
    },
    {
      id: "verify",
      title: m.computers_ssh_verify_release(),
      status: "done",
      detail: "v0.8.0 · Sigstore",
    },
    {
      id: "connect",
      title: m.computers_ssh_connect(),
      status: "done",
      detail: `${targetAddress} · linux_x86_64`,
    },
    {
      id: "install",
      title: installTitle,
      status: "running",
      detail: m.computers_ssh_download(),
    },
    { id: "service", title: m.computers_ssh_start_service(), status: "pending" },
    { id: "link", title: m.computers_ssh_link(), status: "pending" },
    { id: "forward", title: m.computers_ssh_open(), status: "pending" },
  ];
}

export function buildSshUpdateSteps(
  state: UpdateRunState,
  computerName: string
): StepProgressItem[] {
  if (state === "provenance_failed") {
    return [
      {
        id: "verify",
        title: m.computers_ssh_verify_version(),
        status: "failed",
        caption: m.computers_ssh_verification_failed(),
      },
      { id: "install", title: m.computers_ssh_install_version(), status: "pending" },
      {
        id: "restart",
        title: m.computers_ssh_restart({ computer: computerName }),
        status: "pending",
      },
      { id: "reconnect", title: m.computers_ssh_open(), status: "pending" },
    ];
  }
  if (state === "done") {
    return [
      {
        id: "verify",
        title: m.computers_ssh_verify_version(),
        status: "done",
        detail: m.computers_ssh_verified(),
      },
      { id: "install", title: m.computers_ssh_install_version(), status: "done", detail: "v0.8.0" },
      {
        id: "restart",
        title: m.computers_ssh_restart({ computer: computerName }),
        status: "done",
        detail: "systemd --user",
      },
      {
        id: "reconnect",
        title: m.computers_ssh_open(),
        status: "done",
        detail: m.computers_ssh_connected(),
      },
    ];
  }
  if (state === "running") {
    return [
      {
        id: "verify",
        title: m.computers_ssh_verify_version(),
        status: "done",
        detail: m.computers_ssh_verified(),
      },
      {
        id: "install",
        title: m.computers_ssh_install_version(),
        status: "running",
        detail: m.computers_ssh_upload(),
      },
      {
        id: "restart",
        title: m.computers_ssh_restart({ computer: computerName }),
        status: "pending",
      },
      { id: "reconnect", title: m.computers_ssh_open(), status: "pending" },
    ];
  }
  return [
    { id: "verify", title: m.computers_ssh_verify_version(), status: "pending" },
    { id: "install", title: m.computers_ssh_install_version(), status: "pending" },
    {
      id: "restart",
      title: m.computers_ssh_restart({ computer: computerName }),
      status: "pending",
    },
    { id: "reconnect", title: m.computers_ssh_open(), status: "pending" },
  ];
}

export function buildHealthyDiagnosisSteps(computer: ComputerFixture): StepProgressItem[] {
  return [
    {
      id: "cloud",
      title: m.computers_compozy_cloud(),
      status: "done",
      detail: m.computers_ssh_age(),
      caption: m.computers_ssh_verified_grant(),
    },
    {
      id: "route",
      title: m.computers_ssh_route(),
      status: "done",
      detail: m.computers_ssh_age(),
      caption: computer.routeInUse
        ? m.computers_ssh_route_connected({ route: computer.routeInUse.label })
        : m.computers_ssh_healthy(),
    },
    {
      id: "computer",
      title: m.computers_ssh_computer(),
      status: "done",
      detail: m.computers_ssh_age(),
      caption: `CompozyOS ${computer.version}`,
    },
    {
      id: "sign_in",
      title: m.computers_ssh_sign_in(),
      status: "done",
      detail: m.computers_ssh_age(),
      caption: m.computers_ssh_granted({ count: computer.scopes.length }),
    },
  ];
}
