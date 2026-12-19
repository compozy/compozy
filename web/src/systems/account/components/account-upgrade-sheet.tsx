import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import {
  CheckCircle2,
  ExternalLink,
  Globe,
  Info,
  Laptop,
  RefreshCw,
  Smartphone,
  Sparkles,
  TriangleAlert,
  Webhook,
} from "@compozy/ui/icons";

import {
  ActionResultBanner,
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Pill,
  RadioCardGroup,
  Spinner,
  dialogShellClass,
  type RadioCardGroupOption,
} from "@compozy/ui";

import {
  StepProgressList,
  type StepProgressItem,
} from "@/systems/computers/components/step-progress-list";
import type { Locale } from "@compozy/i18n";
import { accountPlanOptions, accountPlanBenefits } from "../lib/plan-options";

import { useUpgradeSheetControls } from "../hooks/use-upgrade-sheet-controls";

export type UpgradeSheetPhase = "select" | "waiting" | "waiting_timeout" | "done";
export type UpgradeInterval = "year" | "month";

export interface UpgradeSheetProps {
  open: boolean;
  /** Controlled phase for live checkout flows; omit for standalone/prototype usage. */
  phase?: UpgradeSheetPhase;
  initialPhase?: UpgradeSheetPhase;
  /** Controlled interval for live checkout flows; omit for standalone/prototype usage. */
  interval?: UpgradeInterval;
  initialInterval?: UpgradeInterval;
  onIntervalChange?: (next: UpgradeInterval) => void;
  /** Shown on `select` when returning from a cancelled checkout wait. */
  checkoutCancelled?: boolean;
  /** Shown on `select` when `POST /api/account/checkout` fails. */
  checkoutError?: string | null;
  isStartingCheckout?: boolean;
  isCheckingStatus?: boolean;
  onClose: () => void;
  onCancelWaiting?: () => void;
  onContinueToCheckout?: (interval: UpgradeInterval) => void;
  onReopenCheckout?: () => void;
  onCheckAgain?: () => void;
  onCompleteUpgrade?: () => void;
}

const BENEFIT_ICONS = {
  computers: Laptop,
  "hosted-route": Globe,
  phone: Smartphone,
  webhooks: Webhook,
} as const;

function planOptions(locale: Locale): RadioCardGroupOption<UpgradeInterval>[] {
  return accountPlanOptions(locale).map(option => ({
    value: option.interval,
    title: option.title,
    badge: option.badge ? (
      <Pill size="xs" tone="brand">
        {option.badge}
      </Pill>
    ) : undefined,
    description: (
      <span className="mt-1 flex flex-col gap-0.5">
        <span className="text-heading font-semibold text-fg-strong tabular-nums">
          {option.price}
        </span>
        <span className="text-meta text-muted-foreground">{option.cadenceDetail}</span>
      </span>
    ),
    className: "p-3.5",
  }));
}

/**
 * Upgrade to Compozy Pro dialog (`_uiux.md` U9, US-002):
 * - Annual pre-selected with monthly equivalent and savings badge
 * - Tax line and concise 4-item Pro benefit list
 * - Live post-checkout states: Waiting for checkout, 15m Check again, Cancelled, You're on Pro
 */
export function UpgradeSheet(props: UpgradeSheetProps) {
  const locale = useLocale();

  const {
    open,
    checkoutCancelled = false,
    checkoutError = null,
    isStartingCheckout = false,
    isCheckingStatus = false,
    onClose,
    onReopenCheckout,
  } = props;
  const {
    phase,
    interval,
    handleIntervalChange,
    handleContinue,
    handleCheckAgain,
    handleFinish,
    handleCancelWaiting,
  } = useUpgradeSheetControls(props);
  if (!open) return null;

  const plans = accountPlanOptions(locale);
  const selectedPlan = plans.find(option => option.interval === interval) ?? plans[0]!;
  const done = phase === "done";
  const timedOut = phase === "waiting_timeout";
  const waiting = phase === "waiting" || timedOut;

  return (
    <Dialog
      onOpenChange={next => {
        if (!next) onClose();
      }}
      open={open}
    >
      <DialogContent
        className={`${dialogShellClass("sm")} z-[60]`}
        data-phase={phase}
        data-testid="account-upgrade-sheet"
        showCloseButton={false}
        unframed
      >
        <UpgradeSheetHeader done={done} onClose={onClose} />

        <EntityDialogBody className="@container/upgrade flex flex-col gap-5">
          {phase === "select" ? (
            <UpgradePlanSelection
              checkoutCancelled={checkoutCancelled}
              checkoutError={checkoutError}
              interval={interval}
              onIntervalChange={handleIntervalChange}
            />
          ) : null}
          {waiting ? (
            <UpgradeCheckoutWait
              isCheckingStatus={isCheckingStatus}
              onCheckAgain={handleCheckAgain}
              onReopenCheckout={onReopenCheckout}
              planTitle={selectedPlan.title}
              timedOut={timedOut}
            />
          ) : null}
          {done ? <UpgradeComplete planTitle={selectedPlan.title} /> : null}
        </EntityDialogBody>

        {phase === "select" ? (
          <EntityDialogFooter
            cancelLabel={m.account_cancel({}, { locale })}
            hint={m.account_checkout_opens_in_your_browser({}, { locale })}
            isSaving={isStartingCheckout}
            onCancel={onClose}
            onPrimary={handleContinue}
            primaryDisabled={isStartingCheckout}
            primaryIcon={ExternalLink}
            primaryLabel={m.account_continue_to_checkout({}, { locale })}
          />
        ) : null}

        {waiting ? (
          <UpgradeCheckoutFooter
            isCheckingStatus={isCheckingStatus}
            onCancel={handleCancelWaiting}
            onCheckAgain={handleCheckAgain}
            onReopenCheckout={onReopenCheckout}
            timedOut={timedOut}
          />
        ) : null}

        {done ? (
          <DialogFooter className="min-h-editor-footer items-center" variant="ruled">
            <Button onClick={handleFinish} type="button">
              {m.account_done({}, { locale })}
            </Button>
          </DialogFooter>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function UpgradeSheetHeader({ done, onClose }: { done: boolean; onClose: () => void }) {
  const locale = useLocale();

  return (
    <EntityDialogHeader
      description={
        done
          ? m.account_your_pro_plan_is_active_across_your_account({}, { locale })
          : m.account_everything_on_this_computer_stays_free_pro_adds_remote_scale_and(
              {},
              { locale }
            )
      }
      icon={done ? CheckCircle2 : Sparkles}
      onClose={onClose}
      title={
        done
          ? m.account_youre_on_pro({}, { locale })
          : m.account_upgrade_to_compozy_pro({}, { locale })
      }
      tone={done ? "neutral" : "brand"}
    />
  );
}

function UpgradeCheckoutFooter({
  isCheckingStatus,
  onCancel,
  onCheckAgain,
  onReopenCheckout,
  timedOut,
}: {
  isCheckingStatus: boolean;
  onCancel: () => void;
  onCheckAgain: () => void;
  onReopenCheckout?: () => void;
  timedOut: boolean;
}) {
  const locale = useLocale();

  const checkingStatus = timedOut && isCheckingStatus;
  return (
    <EntityDialogFooter
      cancelLabel={m.account_cancel({}, { locale })}
      hint={m.account_closing_this_window_will_not_cancel_a_completed({}, { locale })}
      isSaving={checkingStatus}
      onCancel={onCancel}
      onPrimary={timedOut ? onCheckAgain : () => onReopenCheckout?.()}
      primaryDisabled={checkingStatus}
      primaryIcon={timedOut ? RefreshCw : ExternalLink}
      primaryLabel={
        timedOut ? m.account_check_again({}, { locale }) : m.account_reopen_checkout({}, { locale })
      }
    />
  );
}

function UpgradePlanSelection({
  checkoutCancelled,
  checkoutError,
  interval,
  onIntervalChange: handleIntervalChange,
}: {
  checkoutCancelled: boolean;
  checkoutError: string | null;
  interval: UpgradeInterval;
  onIntervalChange: (next: UpgradeInterval) => void;
}) {
  const locale = useLocale();

  return (
    <>
      {checkoutCancelled ? (
        <Alert
          className="py-2.5"
          data-testid="upgrade-sheet-cancelled"
          role="status"
          variant="info"
        >
          <Info aria-hidden="true" />
          <AlertDescription>
            {m.account_checkout_was_cancelled_nothing_was_charged({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      {checkoutError ? (
        <Alert
          className="py-2.5"
          data-testid="upgrade-sheet-error"
          role="alert"
          variant="destructive"
        >
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>{checkoutError}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-col gap-2">
        <RadioCardGroup
          aria-label={m.account_choose_a_billing_period({}, { locale })}
          className="grid-cols-1 gap-2.5 @sm/upgrade:grid-cols-2"
          onValueChange={handleIntervalChange}
          options={planOptions(locale)}
          value={interval}
        />
        <p className="text-meta text-muted-foreground">
          {m.account_prices_in_usd_plus_applicable_taxes_calculated_at({}, { locale })}
        </p>
      </div>

      <div className="flex flex-col gap-2.5 border-t border-line-soft pt-4">
        <p className="eyebrow text-subtle">{m.account_what_pro_adds({}, { locale })}</p>
        <ul className="flex flex-col gap-2.5">
          {accountPlanBenefits(locale).map(benefit => {
            const Icon = BENEFIT_ICONS[benefit.id as keyof typeof BENEFIT_ICONS] ?? Sparkles;
            return (
              <li className="flex items-start gap-2.5" key={benefit.id}>
                <span
                  aria-hidden="true"
                  className="mt-0.5 inline-flex size-5 shrink-0 items-center justify-center rounded-sm bg-surface-2 text-fg"
                >
                  <Icon className="size-3" />
                </span>
                <div className="min-w-0">
                  <p className="text-small-body font-medium text-fg">{benefit.label}</p>
                  <p className="text-meta text-muted-foreground">{benefit.detail}</p>
                </div>
              </li>
            );
          })}
        </ul>
      </div>
    </>
  );
}

function UpgradeCheckoutWait({
  timedOut,
  planTitle,
  onReopenCheckout,
  onCheckAgain: handleCheckAgain,
  isCheckingStatus,
}: {
  timedOut: boolean;
  planTitle: string;
  onReopenCheckout?: () => void;
  onCheckAgain: () => void;
  isCheckingStatus: boolean;
}) {
  const locale = useLocale();

  const waitingSteps: StepProgressItem[] = [
    {
      id: "open-browser",
      title: m.account_opened_stripe_checkout_in_your_browser({}, { locale }),
      status: "done",
      detail: planTitle,
      action: (
        <Button onClick={() => onReopenCheckout?.()} size="xs" type="button" variant="ghost">
          <ExternalLink aria-hidden="true" />
          {m.account_reopen({}, { locale })}
        </Button>
      ),
    },
    {
      id: "wait-confirmation",
      title: timedOut
        ? m.account_still_waiting_for_checkout({}, { locale })
        : m.account_waiting_for_checkout({}, { locale }),
      status: timedOut ? "needs_input" : "running",
      caption: timedOut
        ? m.account_already_finished_paying_in_your_browser_check_your({}, { locale })
        : m.account_your_plan_updates_here_automatically_within_seconds_after({}, { locale }),
    },
  ];

  return (
    <div className="flex flex-col gap-4">
      <StepProgressList steps={waitingSteps} />

      <div
        aria-live="polite"
        className="flex flex-wrap items-center justify-between gap-2 border-t border-line-soft pt-3.5 text-meta text-muted-foreground"
      >
        <span className="inline-flex items-center gap-2">
          {!timedOut ? (
            <>
              <Spinner aria-hidden="true" className="size-3" />
              <span>{m.account_listening_for_account_update({}, { locale })}</span>
            </>
          ) : (
            <span>{m.account_still_waiting_check_again({}, { locale })}</span>
          )}
        </span>
        <Button
          disabled={isCheckingStatus}
          onClick={handleCheckAgain}
          size="xs"
          type="button"
          variant={timedOut ? "secondary" : "ghost"}
        >
          {isCheckingStatus ? (
            <Spinner aria-hidden="true" className="size-3" />
          ) : (
            <RefreshCw aria-hidden="true" />
          )}
          {m.account_check_again({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function UpgradeComplete({ planTitle }: { planTitle: string }) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-4">
      <ActionResultBanner
        description={m.account_unlimited_computers_hosted_routes_phone_access_and_hosted(
          {},
          { locale }
        )}
        icon={CheckCircle2}
        title={m.account_youre_on_pro({}, { locale })}
        tone="success"
      />
      <div className="flex flex-col divide-y divide-line-soft border-t border-line-soft">
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5 text-small-body">
          <span className="text-muted-foreground">
            {m.account_remote_computers({}, { locale })}
          </span>
          <span className="font-medium text-fg">{m.account_unlimited({}, { locale })}</span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_hosted_routes({}, { locale })}</span>
          <span className="font-medium text-fg tabular-nums">
            {m.account_up_to_10_computers({}, { locale })}
          </span>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5 text-small-body">
          <span className="text-muted-foreground">{m.account_plan({}, { locale })}</span>
          <span className="font-medium text-fg">{planTitle}</span>
        </div>
      </div>
    </div>
  );
}
