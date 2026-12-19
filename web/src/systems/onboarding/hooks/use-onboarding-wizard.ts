import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/onboarding";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { toast } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";

import { focusUser } from "@/systems/workspace";

import { onboardingDraftStore } from "../stores/use-onboarding-draft-store";
import { useCompleteOnboarding } from "./use-complete-onboarding";
import {
  useOnboardingDefaultModel,
  type OnboardingDefaultModelApi,
} from "./use-onboarding-default-model";
import { useOnboardingWorkspaces, type OnboardingWorkspacesApi } from "./use-onboarding-workspaces";

export const ONBOARDING_STEP_COUNT = 2;

/**
 * The step strip carries progress and the footer carries what will be saved, so
 * a pane only needs a heading that stands alone. Skip and default
 * consequences the heading does not name live in `help`.
 */
export interface OnboardingStepMeta {
  title: string;
  help: string;
}

export function onboardingStepMeta(step: number, locale: Locale = getLocale()): OnboardingStepMeta {
  const steps: Record<number, OnboardingStepMeta> = {
    1: {
      title: m.onboarding_choose_the_model_your_agents_run_on({}, { locale }),
      help: m.onboarding_new_agents_use_this_model_you_can_change({}, { locale }),
    },
    2: {
      title: m.onboarding_choose_a_project_folder({}, { locale }),
      help: m.onboarding_agents_can_read_and_change_files_in_the({}, { locale }),
    },
  };

  return steps[step] ?? steps[1];
}

export interface OnboardingWizardApi {
  step: number;
  maxStep: number;
  meta: OnboardingStepMeta;
  defaultModel: OnboardingDefaultModelApi;
  workspaces: OnboardingWorkspacesApi;
  canContinue: boolean;
  isLastStep: boolean;
  isBusy: boolean;
  commitError: string | null;
  goToStep: (step: number) => void;
  back: () => void;
  next: () => Promise<void>;
  skipToUser: () => Promise<void>;
}

export function useOnboardingWizard(onComplete: () => void): OnboardingWizardApi {
  const locale = useLocale();
  const step = useSelector(onboardingDraftStore, state => state.context.step);
  const maxStep = useSelector(onboardingDraftStore, state => state.context.maxStep);

  const defaultModel = useOnboardingDefaultModel();
  const workspaces = useOnboardingWorkspaces();
  const complete = useCompleteOnboarding();
  const [commitError, setCommitError] = useState<string | null>(null);
  const workspaceBusy = workspaces.isResolving || workspaces.isRemoving;

  const canContinue = step === 1 ? defaultModel.isValid : !workspaceBusy;

  const goToStep = (next: number) => {
    if (next < 1 || next > ONBOARDING_STEP_COUNT || next > maxStep) return;
    onboardingDraftStore.trigger.stepVisited({ step: next });
  };

  const back = () => {
    if (step > 1) {
      onboardingDraftStore.trigger.stepVisited({ step: step - 1 });
    }
  };

  const finish = async (destination: "current" | "user") => {
    setCommitError(null);
    try {
      await complete.mutateAsync();
      // Skipping projects lands in User: work runs in the home folder.
      if (destination === "user") focusUser();
      onboardingDraftStore.trigger.draftCleared();
      onComplete();
    } catch (error) {
      const message =
        error instanceof Error
          ? error.message
          : m.onboarding_failed_to_finish_onboarding({}, { locale });
      setCommitError(message);
      toast.error(message);
    }
  };

  const next = async () => {
    setCommitError(null);
    if (workspaceBusy) return;
    if (step === 1) {
      try {
        await defaultModel.commit();
      } catch (error) {
        const message =
          error instanceof Error
            ? error.message
            : m.onboarding_failed_to_save_your_default_model({}, { locale });
        setCommitError(message);
        toast.error(message);
        return;
      }
      onboardingDraftStore.trigger.stepVisited({ step: 2 });
      return;
    }
    if (step === 2) {
      await finish("current");
      return;
    }
  };

  const skipToUser = async () => {
    if (step !== 2 || workspaceBusy || complete.isPending) return;
    await finish("user");
  };

  return {
    step,
    maxStep,
    meta: onboardingStepMeta(step, locale),
    defaultModel,
    workspaces,
    canContinue,
    isLastStep: step === ONBOARDING_STEP_COUNT,
    isBusy: defaultModel.isCommitting || workspaceBusy || complete.isPending,
    commitError,
    goToStep,
    back,
    next,
    skipToUser,
  };
}
