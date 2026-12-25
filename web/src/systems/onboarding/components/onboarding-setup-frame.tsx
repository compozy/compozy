import * as m from "@compozy/i18n/messages/onboarding";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";
import { Lock } from "@compozy/ui/icons";

import { Dialog, DialogContent, DialogTitle, Icon, Logo, Pill, cn } from "@compozy/ui";

import type { OnboardingWizardApi } from "../hooks/use-onboarding-wizard";
import { useSetupBodyHeight } from "../hooks/use-setup-body-height";
import { onboardingSummary } from "../lib/onboarding-summary";
import { OnboardingSetupFooter } from "./onboarding-setup-footer";
import { OnboardingStepStrip } from "./onboarding-step-strip";
import { StepDefaultModel } from "./step-default-model";
import { StepWorkspaces } from "./step-workspaces";

export interface OnboardingSetupFrameProps {
  wizard: OnboardingWizardApi;
}

/**
 * First-run setup wears the window grammar without being a window: identity in a
 * 52px head, progress in the strip a window gives its context tools, an animated
 * body that takes each step's shape, and a 58px action footer. It cannot be
 * closed, minimised or zoomed, so it renders no control it would have to disable
 * — there are no traffic lights.
 *
 * Presentational: every value comes from `wizard`, so the frame is storyable and
 * testable without a daemon.
 */
export function OnboardingSetupFrame({ wizard }: OnboardingSetupFrameProps) {
  const locale = useLocale();
  const { height: bodyHeight, measureRef } = useSetupBodyHeight();
  // Opening lands on the step title so a reader hears the question first; the
  // default (first tabbable) would ring the progress strip before any input.
  const titleRef = useRef<HTMLHeadingElement>(null);
  const model = wizard.defaultModel;
  const summary = onboardingSummary(
    {
      step: wizard.step,
      commitError: wizard.commitError,
      configurationError: model.configurationError,
      runtime: {
        providerName: model.providerName,
        modelName: model.modelName,
        reasoningLabel: model.reasoningLabel,
        authMode: model.authMode,
        envVar: model.envVar,
      },
      workspaces: wizard.workspaces.workspaces,
    },
    locale
  );

  return (
    <Dialog open disablePointerDismissal onOpenChange={() => {}}>
      <DialogContent
        unframed
        showCloseButton={false}
        // Blocking by construction: Esc and outside presses are inert, so assistive
        // tech gets the explicit-choice contract the interaction already implements.
        role="alertdialog"
        initialFocus={titleRef}
        data-testid="onboarding-setup-panel"
        data-step={wizard.step}
        className={cn(
          "flex max-h-[calc(100dvh-3rem)] flex-col overflow-y-auto overscroll-contain",
          // Beats DIALOG_CONTENT_BASE's `sm:max-w-sm` without dropping the viewport
          // guard: the 960px step-2 panel must still fit a 768px window.
          "sm:max-w-[calc(100%-3rem)]",
          "transition-[width] duration-shell-slow ease-spring motion-reduce:transition-none in-[html[data-reduce-motion=true]]:transition-none",
          wizard.step === 2 ? "w-setup-panel-wide" : "w-setup-panel",
          // Below md the panel is the whole viewport: a sheet, not a dialog.
          "max-md:top-0 max-md:left-0 max-md:h-dvh max-md:max-h-none max-md:w-full max-md:max-w-full",
          "max-md:translate-x-0 max-md:translate-y-0 max-md:rounded-none"
        )}
      >
        <header className="flex min-h-setup-head flex-none flex-wrap items-center gap-x-2.5 gap-y-1 border-b border-line px-4 py-2 md:px-6">
          <Logo variant="symbol" decorative className="size-5" />
          <DialogTitle className="text-modal-title font-medium tracking-modal-title text-fg">
            {m.onboarding_set_up_compozy_os({}, { locale })}
          </DialogTitle>
          <span aria-hidden="true" className="min-w-2 flex-1" />
          <Pill
            size="md"
            tone="neutral"
            className="flex-none"
            title={m.onboarding_compozy_os_runs_on_this_machine_no_account({}, { locale })}
          >
            <Icon as={Lock} size="sm" aria-hidden="true" />
            {m.onboarding_runs_locally({}, { locale })}
          </Pill>
        </header>

        <OnboardingStepStrip
          step={wizard.step}
          maxStep={wizard.maxStep}
          busy={wizard.isBusy}
          onSelect={wizard.goToStep}
        />

        <div
          data-slot="onboarding-setup-body"
          className={cn(
            "relative min-h-24 shrink overflow-y-auto",
            "transition-[height] duration-shell-slow ease-spring motion-reduce:transition-none in-[html[data-reduce-motion=true]]:transition-none",
            "max-md:h-auto max-md:flex-1"
          )}
          style={bodyHeight === null ? undefined : { height: `${bodyHeight}px` }}
        >
          <div key={wizard.step} className="onboarding-setup-pane-in">
            <div ref={measureRef} className="flex flex-col px-6 pt-5.5 pb-6.5 max-md:px-4">
              <h3
                ref={titleRef}
                tabIndex={-1}
                className="text-compact-h1 font-medium tracking-compact-h1 text-fg outline-none"
              >
                {wizard.meta.title}
              </h3>
              <p
                className="mt-1 text-small-body text-muted-foreground"
                data-testid={wizard.step === 2 ? "onboarding-workspace-help" : undefined}
              >
                {wizard.meta.help}
              </p>
              {wizard.step === 1 ? (
                <StepDefaultModel model={wizard.defaultModel} />
              ) : (
                <StepWorkspaces
                  onSkip={() => void wizard.skipToUser()}
                  skipDisabled={wizard.isBusy}
                  workspaces={wizard.workspaces}
                />
              )}
            </div>
          </div>
        </div>

        <OnboardingSetupFooter
          summary={summary}
          actions={{
            label: wizard.isLastStep
              ? m.onboarding_finish_setup({}, { locale })
              : m.onboarding_continue({}, { locale }),
            canContinue: wizard.canContinue,
            canGoBack: wizard.step > 1,
            busy: wizard.isBusy,
          }}
          onBack={wizard.back}
          onContinue={() => void wizard.next()}
        />
      </DialogContent>
    </Dialog>
  );
}
