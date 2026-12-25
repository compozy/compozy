import * as m from "@compozy/i18n/messages/onboarding";
import { getLocale, type Locale } from "@compozy/i18n";
import type { OnboardingAuthMode } from "../stores/use-onboarding-draft-store";

/** Id of the footer summary line; fields in error describe themselves through it. */
export const ONBOARDING_SUMMARY_ID = "onboarding-setup-summary";

export type OnboardingSummaryTone = "neutral" | "destructive";

/** What the footer states will be saved when the operator continues. */
export interface OnboardingSummary {
  label: string;
  value: string;
  tone: OnboardingSummaryTone;
}

export interface OnboardingSummaryInput {
  step: number;
  /** A save that failed; reported before anything the step still needs. */
  commitError: string | null;
  /** An answer the step still needs; takes over the footer when present. */
  configurationError: string | null;
  runtime: {
    providerName: string;
    modelName: string;
    /** Effort label, or null when the model exposes no selectable levels. */
    reasoningLabel: string | null;
    authMode: OnboardingAuthMode;
    envVar: string;
  };
  workspaces: readonly { name: string }[];
}

function authSummary(authMode: OnboardingAuthMode, envVar: string, locale: Locale): string {
  if (authMode === "native_cli") return m.onboarding_existing_sign_in({}, { locale });
  const target = envVar.trim();
  return target.length > 0
    ? m.onboarding_api_key_from({ target }, { locale })
    : m.onboarding_api_key({}, { locale });
}

function runtimeSummary(
  runtime: OnboardingSummaryInput["runtime"],
  locale: Locale
): OnboardingSummary {
  const provider = runtime.providerName.trim();
  const model = runtime.modelName.trim();
  if (provider.length === 0 && model.length === 0) {
    return {
      label: m.onboarding_saves_as_your_default({}, { locale }),
      value: m.onboarding_nothing_selected_yet_pick_a_provider_and_model({}, { locale }),
      tone: "neutral",
    };
  }
  const bits = [provider, model].filter(bit => bit.length > 0);
  if (runtime.reasoningLabel !== null) bits.push(runtime.reasoningLabel);
  bits.push(authSummary(runtime.authMode, runtime.envVar, locale));
  return {
    label: m.onboarding_saves_as_your_default({}, { locale }),
    value: bits.join(" · "),
    tone: "neutral",
  };
}

function workspacesSummary(
  workspaces: OnboardingSummaryInput["workspaces"],
  locale: Locale
): OnboardingSummary {
  if (workspaces.length === 0) {
    return {
      label: m.onboarding_projects({}, { locale }),
      value: m.onboarding_none_yet({}, { locale }),
      tone: "neutral",
    };
  }
  const count =
    workspaces.length === 1
      ? m.onboarding_1_folder({}, { locale })
      : m.onboarding_folders({ count: workspaces.length.toLocaleString(locale) }, { locale });
  return {
    label: m.onboarding_projects({}, { locale }),
    value: `${count} · ${workspaces.map(workspace => workspace.name).join(", ")}`,
    tone: "neutral",
  };
}

function errorSummary(label: string, message: string | null): OnboardingSummary | null {
  if (message === null || message.trim().length === 0) return null;
  return { label, value: message, tone: "destructive" };
}

/**
 * The footer answers one question — "what happens when I press Continue?" — so
 * a failed save or an unanswered requirement replaces the summary rather than
 * sitting beside it.
 */
export function onboardingSummary(
  input: OnboardingSummaryInput,
  locale: Locale = getLocale()
): OnboardingSummary {
  const error =
    errorSummary(m.onboarding_couldnt_save({}, { locale }), input.commitError) ??
    errorSummary(m.onboarding_needs_an_answer({}, { locale }), input.configurationError);
  if (error) return error;
  return input.step === 1
    ? runtimeSummary(input.runtime, locale)
    : workspacesSummary(input.workspaces, locale);
}
