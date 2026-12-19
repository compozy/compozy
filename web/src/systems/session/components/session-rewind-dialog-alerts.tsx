import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
/**
 * Recovery inspection panel and structured error alert for `SessionRewindDialogView`
 * (`_dx.md` §4, `_uiux.md` S2, CR-006).
 */
import { RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { useId, useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Checkbox,
  Spinner,
} from "@compozy/ui";

import type { SessionRewindErrorState } from "../lib/session-rewind-types";

function resolveNonBlank(value: string | undefined): string {
  return typeof value === "string" && value.trim().length > 0 ? value : "";
}

function RewindRecoveryAcknowledgeForm({
  exactRoot,
  disabled,
  recoveringCheckout,
  onRecoverCheckout,
}: {
  exactRoot: string;
  disabled: boolean;
  recoveringCheckout: boolean;
  onRecoverCheckout?: () => void;
}) {
  const locale = useLocale();

  const [acknowledged, setAcknowledged] = useState(false);
  const checkboxId = useId();
  const hasEdgeWhitespace = exactRoot !== exactRoot.trim();
  const buttonDisabled = disabled || recoveringCheckout || !onRecoverCheckout || !acknowledged;

  return (
    <>
      <div className="rounded-sm border border-line-soft bg-surface-1 px-2.5 py-1.5">
        <span className="block text-eyebrow text-subtle">
          {m.session_dialogs_affected_checkout({}, { locale })}
        </span>
        <span className="inline-flex max-w-full items-baseline font-mono text-mono-id break-all text-fg">
          {hasEdgeWhitespace ? (
            <span aria-hidden="true" className="select-none text-subtle">
              &ldquo;
            </span>
          ) : null}
          <code
            className="font-mono text-mono-id whitespace-pre-wrap break-all text-fg"
            data-testid="rewind-recovery-checkout-root"
          >
            {exactRoot}
          </code>
          {hasEdgeWhitespace ? (
            <span aria-hidden="true" className="select-none text-subtle">
              &rdquo;
            </span>
          ) : null}
        </span>
        {hasEdgeWhitespace ? (
          <span
            className="mt-1 block text-eyebrow text-muted-foreground"
            data-testid="rewind-recovery-whitespace-hint"
          >
            {m.session_dialogs_path_contains_leading_or_trailing_whitespace({}, { locale })}
          </span>
        ) : null}
      </div>
      <label
        className="flex cursor-pointer items-start gap-2 text-form-hint text-fg-2"
        htmlFor={checkboxId}
      >
        <Checkbox
          checked={acknowledged}
          className="mt-0.5 shrink-0"
          data-testid="rewind-recovery-acknowledge-checkbox"
          disabled={disabled || recoveringCheckout}
          id={checkboxId}
          onCheckedChange={checked => setAcknowledged(checked === true)}
        />
        <span>
          {m.session_dialogs_i_inspected_this_checkout_on_disk_and_understand({}, { locale })}
        </span>
      </label>
      <div className="flex items-center gap-2 pt-0.5">
        <Button
          className="bg-popover"
          data-testid="rewind-recover-checkout"
          disabled={buttonDisabled}
          onClick={onRecoverCheckout}
          size="xs"
          type="button"
          variant="outline"
        >
          {recoveringCheckout ? <Spinner aria-hidden="true" className="size-3" /> : null}
          {m.session_dialogs_acknowledge_recovery({}, { locale })}
        </Button>
      </div>
    </>
  );
}

function RewindRecoveryCliGuidance({ workspaceId }: { workspaceId?: string }) {
  const locale = useLocale();

  const cliWorkspace = workspaceId?.trim() || "<workspace-id>";
  return (
    <div
      className="flex flex-col gap-1.5 rounded-sm border border-line-soft bg-surface-1 px-2.5 py-2 text-form-hint text-muted-foreground"
      data-testid="rewind-recovery-cli-guidance"
    >
      <p>{m.session_dialogs_the_exact_affected_checkout_or_recovery_token_could({}, { locale })}</p>
      <code className="font-mono text-mono-id break-all text-fg">
        compozy session checkpoints recover --workspace {cliWorkspace} --checkout-root
        &lt;absolute-path&gt; --recovery-token &lt;token&gt; --acknowledge
      </code>
    </div>
  );
}

/**
 * Explicit operator inspection & acknowledgment panel for interrupted checkout recovery (`CR-006`,
 * `ARCH-2`, `_dx.md` §4). Shared identically between fresh preview blocks and submit errors so the
 * operator always inspects disk state and confirms before `acknowledge: true` clears the recovery
 * block and attempts to release the safety pin.
 */
export function RewindRecoveryPanel({
  recoveryCheckoutRoot,
  recoveryToken,
  workspaceId,
  disabled = false,
  recoveringCheckout,
  onRecoverCheckout,
}: {
  /** Exact, caller-authorized recovery checkout root from the daemon (`CR-006`). */
  recoveryCheckoutRoot?: string;
  /** Deterministic digest of the pending recovery records inspected for this checkout (`ARCH-2`). */
  recoveryToken?: string;
  workspaceId?: string;
  disabled?: boolean;
  recoveringCheckout: boolean;
  onRecoverCheckout?: () => void;
}) {
  const locale = useLocale();

  const exactRoot = resolveNonBlank(recoveryCheckoutRoot);
  const exactToken = resolveNonBlank(recoveryToken);
  const canAcknowledgeInUi =
    exactRoot.length > 0 && exactToken.length > 0 && (Boolean(onRecoverCheckout) || disabled);

  return (
    <div
      className="flex flex-col gap-2.5 rounded-md border border-line bg-sunken/70 p-3 text-small-body"
      data-testid="rewind-recovery-panel"
    >
      <p className="font-medium text-fg">
        {m.session_dialogs_inspect_checkout_before_acknowledging_recovery({}, { locale })}
      </p>
      <p className="text-form-hint text-muted-foreground">
        {m.session_dialogs_acknowledging_recovery_clears_the_recovery_block_and_attempts(
          {},
          { locale }
        )}{" "}
        <code className="font-mono text-mono-id text-fg">git status</code>
        {m.session_dialogs_first({}, { locale })}
      </p>

      {canAcknowledgeInUi ? (
        <RewindRecoveryAcknowledgeForm
          disabled={disabled}
          exactRoot={exactRoot}
          key={`${exactRoot}\0${exactToken}`}
          onRecoverCheckout={onRecoverCheckout}
          recoveringCheckout={recoveringCheckout}
        />
      ) : (
        <RewindRecoveryCliGuidance workspaceId={workspaceId} />
      )}
    </div>
  );
}

function deriveErrorAlertFlags({
  error,
  onRefreshPreview,
  onRetryAttempt,
  onSwitchToConversationOnly,
}: {
  error: SessionRewindErrorState;
  onRefreshPreview?: () => void;
  onRetryAttempt?: () => void;
  onSwitchToConversationOnly?: () => void;
}) {
  const showTryAgain = error.attemptLocked === true && Boolean(onRetryAttempt);
  const showRefresh =
    !showTryAgain && Boolean(onRefreshPreview) && error.code !== "session_not_found";
  const showRecoveryPanel = error.canRecoverCheckout === true && !error.attemptLocked;
  const showSwitch =
    !error.attemptLocked &&
    error.canSwitchToConversationOnly &&
    Boolean(onSwitchToConversationOnly);
  const hasActions = showTryAgain || showRefresh || showSwitch;
  return { showTryAgain, showRefresh, showRecoveryPanel, showSwitch, hasActions };
}

function RewindErrorAlertButtons({
  busy,
  showTryAgain,
  showRefresh,
  showSwitch,
  onRetryAttempt,
  onRefreshPreview,
  onSwitchToConversationOnly,
}: {
  busy: boolean;
  showTryAgain: boolean;
  showRefresh: boolean;
  showSwitch: boolean;
  onRetryAttempt?: () => void;
  onRefreshPreview?: () => void;
  onSwitchToConversationOnly?: () => void;
}) {
  const locale = useLocale();

  return (
    <AlertActions className="justify-start gap-2 pt-1.5">
      {showTryAgain ? (
        <Button
          className="bg-popover"
          data-testid="rewind-retry-attempt"
          disabled={busy}
          onClick={onRetryAttempt}
          size="xs"
          type="button"
          variant="outline"
        >
          <RefreshCw aria-hidden="true" />
          {m.session_dialogs_try_again({}, { locale })}
        </Button>
      ) : null}
      {showRefresh ? (
        <Button
          className="bg-popover"
          data-testid="rewind-refresh-preview"
          disabled={busy}
          onClick={onRefreshPreview}
          size="xs"
          type="button"
          variant="outline"
        >
          <RefreshCw aria-hidden="true" />
          {m.session_dialogs_refresh_preview({}, { locale })}
        </Button>
      ) : null}
      {showSwitch ? (
        <Button
          data-testid="rewind-switch-conversation-only"
          disabled={busy}
          onClick={onSwitchToConversationOnly}
          size="xs"
          type="button"
          variant="outline"
        >
          {m.session_dialogs_switch_to_conversation_only({}, { locale })}
        </Button>
      ) : null}
    </AlertActions>
  );
}

export function RewindErrorAlert({
  error,
  recoveryCheckoutRoot,
  recoveryToken,
  workspaceId,
  submitting,
  recoveringCheckout,
  onRefreshPreview,
  onRetryAttempt,
  onRecoverCheckout,
  onSwitchToConversationOnly,
}: {
  error: SessionRewindErrorState;
  recoveryCheckoutRoot?: string;
  recoveryToken?: string;
  workspaceId?: string;
  submitting: boolean;
  recoveringCheckout: boolean;
  onRefreshPreview?: () => void;
  onRetryAttempt?: () => void;
  onRecoverCheckout?: () => void;
  onSwitchToConversationOnly?: () => void;
}) {
  const flags = deriveErrorAlertFlags({
    error,
    onRefreshPreview,
    onRetryAttempt,
    onSwitchToConversationOnly,
  });

  return (
    <div className="flex flex-col gap-3">
      <Alert data-testid="rewind-error-alert" variant="destructive">
        <TriangleAlert aria-hidden="true" />
        <AlertTitle>{error.title}</AlertTitle>
        <AlertDescription>{error.description}</AlertDescription>
        {flags.hasActions ? (
          <RewindErrorAlertButtons
            busy={submitting || recoveringCheckout}
            onRefreshPreview={onRefreshPreview}
            onRetryAttempt={onRetryAttempt}
            onSwitchToConversationOnly={onSwitchToConversationOnly}
            showRefresh={flags.showRefresh}
            showSwitch={flags.showSwitch}
            showTryAgain={flags.showTryAgain}
          />
        ) : null}
      </Alert>

      {flags.showRecoveryPanel ? (
        <RewindRecoveryPanel
          disabled={submitting}
          onRecoverCheckout={onRecoverCheckout}
          recoveringCheckout={recoveringCheckout}
          recoveryCheckoutRoot={error.recoveryCheckoutRoot ?? recoveryCheckoutRoot}
          recoveryToken={error.recoveryToken ?? recoveryToken}
          workspaceId={workspaceId}
        />
      ) : null}
    </div>
  );
}
