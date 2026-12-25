import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import type {
  ComputerDiagnosisFixture,
  ComputerDiagnosisStepFixture,
  DiagnosisHop,
} from "../mocks/remote-computers-types";
import type { ComputerPayload } from "../types";

const DIAGNOSIS_HOPS = (locale: Locale): readonly { hop: DiagnosisHop; label: string }[] => [
  {
    hop: "cloud",
    get label() {
      return m.computers_compozy_cloud({}, { locale });
    },
  },
  {
    hop: "route",
    get label() {
      return m.computers_route({}, { locale });
    },
  },
  {
    hop: "computer",
    get label() {
      return m.computers_computer({}, { locale });
    },
  },
  {
    hop: "sign_in",
    get label() {
      return m.computers_sign_in({}, { locale });
    },
  },
];

/** Projects the diagnosis of a `Computer` DTO into its connection check and the steps that can fix it. */
export function buildDiagnosisView(
  computer: ComputerPayload,
  relativeAt: string,
  locale: Locale
): ComputerDiagnosisFixture | null {
  if (!computer.diagnosis) return null;
  const failingStep: DiagnosisHop =
    computer.diagnosis.step === "cloud" ||
    computer.diagnosis.step === "route" ||
    computer.diagnosis.step === "computer" ||
    computer.diagnosis.step === "sign_in"
      ? computer.diagnosis.step
      : "route";
  const signInRefused = computer.diagnosis.code === "ssh_auth_failed";
  const message = signInRefused
    ? m.computers_name_needs_an_ssh_key_or_agent_to_reconnect({ name: computer.name }, { locale })
    : computer.diagnosis.message;
  const failIdx = DIAGNOSIS_HOPS(locale).findIndex(item => item.hop === failingStep);

  const steps: ComputerDiagnosisStepFixture[] = DIAGNOSIS_HOPS(locale).map((item, idx) => {
    if (idx < failIdx) {
      return {
        step: item.hop,
        label: item.label,
        status: "done",
        message:
          item.hop === "cloud"
            ? m.computers_account_verified({}, { locale })
            : item.hop === "route"
              ? (computer.route_in_use?.label ?? m.computers_route_reachable({}, { locale }))
              : `CompozyOS ${computer.version || "connected"}`,
        at: relativeAt || undefined,
      };
    }
    if (idx === failIdx) {
      return {
        step: item.hop,
        label: item.label,
        status: "failed",
        message,
        at: relativeAt || undefined,
      };
    }
    return {
      step: item.hop,
      label: item.label,
      status: "skipped",
      message: m.computers_not_checked({}, { locale }),
    };
  });

  const whatToTry: string[] = [];
  if (signInRefused) {
    whatToTry.push(
      m.computers_load_an_ssh_key_that_name_accepts_then_retry({ name: computer.name }, { locale }),
      m.computers_run_the_update_command_to_enter_the_password_again(
        { computer: computer.id },
        { locale }
      )
    );
  } else if (failingStep === "route") {
    whatToTry.push(
      m.computers_check_that_name_is_powered_on_and_reachable({ name: computer.name }, { locale })
    );
    whatToTry.push(m.computers_open_the_routes_tab_to_remove_stale_or({}, { locale }));
  } else if (failingStep === "sign_in") {
    whatToTry.push(
      m.computers_open_compozyos_on_name_or_a_device_trusted({ name: computer.name }, { locale })
    );
  } else if (failingStep === "computer") {
    whatToTry.push(
      m.computers_check_that_compozyos_is_running_and_up_to({ name: computer.name }, { locale })
    );
  } else if (failingStep === "cloud") {
    whatToTry.push(
      m.computers_check_your_internet_connection_and_compozy_cloud_status({}, { locale })
    );
  }

  return {
    failingStep,
    code: computer.diagnosis.code,
    message,
    at: computer.diagnosis.at,
    whatToTry,
    steps,
  };
}
