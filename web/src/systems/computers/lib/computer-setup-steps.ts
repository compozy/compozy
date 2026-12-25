import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import { isSingular } from "@/lib/plural";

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
export function buildSshSetupSteps(
  {
    stage,
    hostLabel = "staging-box",
    targetAddress = "deploy@10.0.0.71",
    useExistingInstall = false,
    trustPromptNode,
    secretPromptNode,
    planLimitPromptNode,
    unsupportedPromptNode,
    retryAction,
  }: BuildSshSetupStepsOptions,
  locale: Locale = getLocale()
): StepProgressItem[] {
  const installTitle = useExistingInstall
    ? m.computers_ssh_use_version({}, { locale })
    : m.computers_ssh_install_version({}, { locale });

  if (stage === "plan_limit") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan({}, { locale }),
        status: "failed",
        detail: m.computers_ssh_free_limit({}, { locale }),
        caption: m.computers_ssh_free_upgrade({}, { locale }),
        prompt: planLimitPromptNode,
      },
      { id: "verify", title: m.computers_ssh_verify_release({}, { locale }), status: "pending" },
      { id: "connect", title: m.computers_ssh_connect({}, { locale }), status: "pending" },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service({}, { locale }), status: "pending" },
      { id: "link", title: m.computers_ssh_link({}, { locale }), status: "pending" },
      { id: "forward", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }

  if (stage === "trust_host" || stage === "host_key_changed") {
    const isChanged = stage === "host_key_changed";
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan({}, { locale }),
        status: "done",
        detail: m.computers_ssh_unlimited({}, { locale }),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release({}, { locale }),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect({}, { locale }),
        status: isChanged ? "failed" : "needs_input",
        detail: targetAddress,
        caption: isChanged ? undefined : m.computers_ssh_verify_host({}, { locale }),
        prompt: trustPromptNode,
      },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service({}, { locale }), status: "pending" },
      { id: "link", title: m.computers_ssh_link({}, { locale }), status: "pending" },
      { id: "forward", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }

  if (stage === "password" || stage === "agent_secret") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan({}, { locale }),
        status: "done",
        detail: m.computers_ssh_unlimited({}, { locale }),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release({}, { locale }),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect({}, { locale }),
        status: "needs_input",
        detail: targetAddress,
        caption: m.computers_ssh_asked({ host: hostLabel }, { locale }),
        prompt: secretPromptNode,
      },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service({}, { locale }), status: "pending" },
      { id: "link", title: m.computers_ssh_link({}, { locale }), status: "pending" },
      { id: "forward", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }

  if (stage === "unsupported") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan({}, { locale }),
        status: "done",
        detail: m.computers_ssh_unlimited({}, { locale }),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release({}, { locale }),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect({}, { locale }),
        status: "failed",
        detail: "admin@10.0.0.99 · windows_x86_64",
        caption: m.computers_ssh_unsupported({}, { locale }),
        prompt: unsupportedPromptNode,
      },
      { id: "install", title: installTitle, status: "pending" },
      { id: "service", title: m.computers_ssh_start_service({}, { locale }), status: "pending" },
      { id: "link", title: m.computers_ssh_link({}, { locale }), status: "pending" },
      { id: "forward", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }

  if (stage === "failed") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan({}, { locale }),
        status: "done",
        detail: m.computers_ssh_unlimited({}, { locale }),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release({}, { locale }),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect({}, { locale }),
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
      { id: "service", title: m.computers_ssh_start_service({}, { locale }), status: "pending" },
      { id: "link", title: m.computers_ssh_link({}, { locale }), status: "pending" },
      { id: "forward", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }

  if (stage === "done") {
    return [
      {
        id: "admit",
        title: m.computers_ssh_check_plan({}, { locale }),
        status: "done",
        detail: m.computers_ssh_unlimited({}, { locale }),
      },
      {
        id: "verify",
        title: m.computers_ssh_verify_release({}, { locale }),
        status: "done",
        detail: "v0.8.0 · Sigstore",
      },
      {
        id: "connect",
        title: m.computers_ssh_connect({}, { locale }),
        status: "done",
        detail: `${targetAddress} · linux_x86_64`,
      },
      { id: "install", title: installTitle, status: "done", detail: "v0.8.0" },
      {
        id: "service",
        title: m.computers_ssh_start_service({}, { locale }),
        status: "done",
        detail: "systemd --user",
      },
      {
        id: "link",
        title: m.computers_ssh_link({}, { locale }),
        status: "done",
        detail: OWNER_EMAIL,
      },
      {
        id: "forward",
        title: m.computers_ssh_open({}, { locale }),
        status: "done",
        detail: `via SSH ${targetAddress}`,
      },
    ];
  }

  // `running` and `cancel_confirm`
  return [
    {
      id: "admit",
      title: m.computers_ssh_check_plan({}, { locale }),
      status: "done",
      detail: m.computers_ssh_unlimited({}, { locale }),
    },
    {
      id: "verify",
      title: m.computers_ssh_verify_release({}, { locale }),
      status: "done",
      detail: "v0.8.0 · Sigstore",
    },
    {
      id: "connect",
      title: m.computers_ssh_connect({}, { locale }),
      status: "done",
      detail: `${targetAddress} · linux_x86_64`,
    },
    {
      id: "install",
      title: installTitle,
      status: "running",
      detail: m.computers_ssh_download({}, { locale }),
    },
    { id: "service", title: m.computers_ssh_start_service({}, { locale }), status: "pending" },
    { id: "link", title: m.computers_ssh_link({}, { locale }), status: "pending" },
    { id: "forward", title: m.computers_ssh_open({}, { locale }), status: "pending" },
  ];
}

export function buildSshUpdateSteps(
  state: UpdateRunState,
  computerName: string,
  locale: Locale = getLocale()
): StepProgressItem[] {
  if (state === "provenance_failed") {
    return [
      {
        id: "verify",
        title: m.computers_ssh_verify_version({}, { locale }),
        status: "failed",
        caption: m.computers_ssh_verification_failed({}, { locale }),
      },
      { id: "install", title: m.computers_ssh_install_version({}, { locale }), status: "pending" },
      {
        id: "restart",
        title: m.computers_ssh_restart({ computer: computerName }, { locale }),
        status: "pending",
      },
      { id: "reconnect", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }
  if (state === "done") {
    return [
      {
        id: "verify",
        title: m.computers_ssh_verify_version({}, { locale }),
        status: "done",
        detail: m.computers_ssh_verified({}, { locale }),
      },
      {
        id: "install",
        title: m.computers_ssh_install_version({}, { locale }),
        status: "done",
        detail: "v0.8.0",
      },
      {
        id: "restart",
        title: m.computers_ssh_restart({ computer: computerName }, { locale }),
        status: "done",
        detail: "systemd --user",
      },
      {
        id: "reconnect",
        title: m.computers_ssh_open({}, { locale }),
        status: "done",
        detail: m.computers_ssh_connected({}, { locale }),
      },
    ];
  }
  if (state === "running") {
    return [
      {
        id: "verify",
        title: m.computers_ssh_verify_version({}, { locale }),
        status: "done",
        detail: m.computers_ssh_verified({}, { locale }),
      },
      {
        id: "install",
        title: m.computers_ssh_install_version({}, { locale }),
        status: "running",
        detail: m.computers_ssh_upload({}, { locale }),
      },
      {
        id: "restart",
        title: m.computers_ssh_restart({ computer: computerName }, { locale }),
        status: "pending",
      },
      { id: "reconnect", title: m.computers_ssh_open({}, { locale }), status: "pending" },
    ];
  }
  return [
    { id: "verify", title: m.computers_ssh_verify_version({}, { locale }), status: "pending" },
    { id: "install", title: m.computers_ssh_install_version({}, { locale }), status: "pending" },
    {
      id: "restart",
      title: m.computers_ssh_restart({ computer: computerName }, { locale }),
      status: "pending",
    },
    { id: "reconnect", title: m.computers_ssh_open({}, { locale }), status: "pending" },
  ];
}

/** The four hops of a connection. A hop has a caption only after the check passed. */
export function buildConnectionCheckSteps(
  computer: ComputerFixture,
  passed: boolean,
  locale: Locale = getLocale()
): StepProgressItem[] {
  const hops = [
    {
      id: "cloud",
      title: m.computers_compozy_cloud({}, { locale }),
      caption: m.computers_ssh_verified_grant({}, { locale }),
    },
    {
      id: "route",
      title: m.computers_ssh_route({}, { locale }),
      caption: computer.routeInUse
        ? m.computers_ssh_route_connected({ route: computer.routeInUse.label }, { locale })
        : m.computers_ssh_healthy({}, { locale }),
    },
    {
      id: "computer",
      title: m.computers_ssh_computer({}, { locale }),
      caption: `CompozyOS ${computer.version}`,
    },
    {
      id: "sign_in",
      title: m.computers_ssh_sign_in({}, { locale }),
      caption: grantedPermissionsText(computer.scopes.length, locale),
    },
  ];
  return hops.map<StepProgressItem>(({ caption, ...hop }) =>
    passed ? { ...hop, caption, status: "done" } : { ...hop, status: "pending" }
  );
}

function grantedPermissionsText(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.computers_ssh_granted_one({ count }, { locale })
    : m.computers_ssh_granted_other({ count }, { locale });
}
