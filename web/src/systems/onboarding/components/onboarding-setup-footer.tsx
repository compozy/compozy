import * as m from "@compozy/i18n/messages/onboarding";
import { useLocale } from "@compozy/i18n/react";
import { Button, Eyebrow, Spinner, cn } from "@compozy/ui";

import { ONBOARDING_SUMMARY_ID, type OnboardingSummary } from "../lib/onboarding-summary";

/** Action posture of the footer for the current step. */
export interface OnboardingSetupActions {
  /** Primary action label — `Continue` until the last step, then `Finish setup`. */
  label: string;
  canContinue: boolean;
  canGoBack: boolean;
  busy: boolean;
}

export interface OnboardingSetupFooterProps {
  summary: OnboardingSummary;
  actions: OnboardingSetupActions;
  onBack: () => void;
  onContinue: () => void;
}

/**
 * The action footer states what pressing Continue will save. When a requirement
 * is unmet the same line carries the reason in danger tone — one place to look,
 * never a summary and an error competing for the operator's attention.
 */
export function OnboardingSetupFooter({
  summary,
  actions,
  onBack,
  onContinue,
}: OnboardingSetupFooterProps) {
  const locale = useLocale();
  const danger = summary.tone === "destructive";

  return (
    <footer
      data-slot="onboarding-setup-footer"
      className="flex min-h-setup-footer flex-none flex-wrap items-center gap-x-4 gap-y-2 border-t border-line-soft px-4 py-2 md:px-6"
    >
      <div
        className="flex min-w-0 grow basis-48 flex-col gap-0.5 wrap-anywhere"
        data-tone={summary.tone}
        {...(danger ? { role: "alert", "data-testid": "onboarding-commit-error" } : {})}
      >
        <Eyebrow className={danger ? "text-destructive" : "text-subtle"}>{summary.label}</Eyebrow>
        <span
          id={ONBOARDING_SUMMARY_ID}
          data-testid="onboarding-summary-value"
          className={cn("text-small-body", danger ? "text-destructive" : "text-muted-foreground")}
        >
          {summary.value}
        </span>
      </div>
      <div className="ms-auto flex min-w-0 flex-wrap items-center justify-end gap-2">
        {actions.canGoBack ? (
          <Button variant="ghost" size="lg" onClick={onBack} disabled={actions.busy}>
            {m.onboarding_back({}, { locale })}
          </Button>
        ) : null}
        <Button
          size="lg"
          onClick={onContinue}
          disabled={!actions.canContinue || actions.busy}
          data-testid="onboarding-continue"
        >
          {actions.busy ? <Spinner /> : null}
          {actions.label}
        </Button>
      </div>
    </footer>
  );
}
