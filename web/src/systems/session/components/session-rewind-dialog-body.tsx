/**
 * Ready-state body and sub-sections for `SessionRewindDialogView` (`_uiux.md` S2).
 */
import {
  Clock,
  FilesIcon,
  GitCommitHorizontalIcon,
  MessageSquare,
  TriangleAlert,
} from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertMeta,
  AlertTitle,
  Eyebrow,
  ToggleGroup,
  ToggleGroupItem,
} from "@compozy/ui";

import { ineligibleRewindMessage, shortCommitSha } from "../lib/session-rewind-view-copy";
import type {
  RewindMode,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "../lib/session-rewind-types";
import { RewindErrorAlert, RewindRecoveryPanel } from "./session-rewind-dialog-alerts";
import { RewindFilesSection } from "./session-rewind-dialog-parts";

function RewindTurnStatusBanner({ preview }: { preview: SessionRewindPreview }) {
  if (preview.pendingInputs > 0) {
    return (
      <Alert data-testid="rewind-queued-blocker" variant="warning">
        <TriangleAlert aria-hidden="true" />
        <AlertTitle>Queued messages are waiting to send</AlertTitle>
        <AlertDescription>Clear queued messages before rewinding this session.</AlertDescription>
      </Alert>
    );
  }
  if (!preview.activeTurnRunning) return null;
  return (
    <div
      className="flex items-start gap-2.5 rounded-md bg-info-tint px-3.5 py-2.5 text-small-body text-fg-2"
      data-testid="rewind-stop-notice"
      role="status"
    >
      <Clock aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-info" />
      <div className="min-w-0 flex-1">
        <p className="font-medium text-fg">The current turn will stop before rewinding.</p>
        {preview.hasOpenDecision ? (
          <p className="mt-0.5 text-form-hint text-muted-foreground">
            The open approval prompt for this turn will also be canceled.
          </p>
        ) : null}
      </div>
    </div>
  );
}

function RewindScopeToggle({
  mode,
  filesEligible,
  controlsDisabled,
  onModeChange,
}: {
  mode: RewindMode;
  filesEligible: boolean;
  controlsDisabled: boolean;
  onModeChange: (mode: RewindMode) => void;
}) {
  return (
    <section className="flex flex-col gap-2">
      <Eyebrow className="text-subtle">What to rewind</Eyebrow>
      <ToggleGroup
        aria-label="Rewind scope"
        className="grid w-full grid-cols-1 rounded-lg bg-sunken p-1 sm:grid-cols-2"
        data-testid="rewind-mode-toggle"
        onValueChange={next => {
          if (controlsDisabled) return;
          const picked = next[0];
          if (picked === "files" || picked === "conversation") {
            onModeChange(picked);
          }
        }}
        spacing={1}
        value={[mode]}
      >
        <ToggleGroupItem
          className="h-auto min-h-9 w-full justify-center gap-2 rounded-md border border-transparent py-1.5 text-center text-small-body whitespace-normal aria-pressed:border-line aria-pressed:bg-surface-2 aria-pressed:text-fg"
          data-testid="rewind-mode-files"
          disabled={!filesEligible || controlsDisabled}
          value="files"
        >
          <FilesIcon aria-hidden="true" className="size-3.5 shrink-0" />
          Conversation and files
        </ToggleGroupItem>
        <ToggleGroupItem
          className="h-auto min-h-9 w-full justify-center gap-2 rounded-md border border-transparent py-1.5 text-center text-small-body whitespace-normal aria-pressed:border-line aria-pressed:bg-surface-2 aria-pressed:text-fg"
          data-testid="rewind-mode-conversation"
          disabled={controlsDisabled}
          value="conversation"
        >
          <MessageSquare aria-hidden="true" className="size-3.5 shrink-0" />
          Conversation only
        </ToggleGroupItem>
      </ToggleGroup>
    </section>
  );
}

function RewindHeadMovedAlert({
  checkpointHeadSha,
  currentHeadSha,
}: {
  checkpointHeadSha?: string;
  currentHeadSha?: string;
}) {
  const fromSha = shortCommitSha(checkpointHeadSha);
  const toSha = shortCommitSha(currentHeadSha);
  return (
    <Alert data-testid="rewind-head-moved-alert" role="status" variant="warning">
      <GitCommitHorizontalIcon aria-hidden="true" />
      <AlertDescription>
        Commits were made since this checkpoint. Restoring files updates your working tree without
        resetting Git history.
      </AlertDescription>
      {fromSha && toSha ? (
        <AlertMeta className="font-mono text-mono-id tabular-nums">
          <span>
            {fromSha} → {toSha}
          </span>
        </AlertMeta>
      ) : null}
    </Alert>
  );
}

function RewindFileEligibilityNotice({
  preview,
  mode,
  workspaceId,
  resolvedRecoveryRoot,
  resolvedRecoveryToken,
  showPreviewRecoveryPanel,
  recoveryDisabled,
  recoveringCheckout,
  onRecoverCheckout,
}: {
  preview: SessionRewindPreview;
  mode: RewindMode;
  workspaceId?: string;
  resolvedRecoveryRoot?: string;
  resolvedRecoveryToken?: string;
  showPreviewRecoveryPanel: boolean;
  recoveryDisabled: boolean;
  recoveringCheckout: boolean;
  onRecoverCheckout?: () => void;
}) {
  if (!preview.fileRestoreEligible) {
    return (
      <div className="flex flex-col gap-3">
        <Alert data-testid="rewind-file-ineligible-alert" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>{ineligibleRewindMessage(preview)}</AlertDescription>
        </Alert>
        {showPreviewRecoveryPanel ? (
          <RewindRecoveryPanel
            disabled={recoveryDisabled}
            onRecoverCheckout={onRecoverCheckout}
            recoveringCheckout={recoveringCheckout}
            recoveryCheckoutRoot={resolvedRecoveryRoot}
            recoveryToken={resolvedRecoveryToken}
            workspaceId={workspaceId}
          />
        ) : null}
      </div>
    );
  }
  if (mode === "files" && preview.headMoved) {
    return (
      <RewindHeadMovedAlert
        checkpointHeadSha={preview.checkpointHeadSha}
        currentHeadSha={preview.currentHeadSha}
      />
    );
  }
  return null;
}

export interface RewindReadyBodyProps {
  preview: SessionRewindPreview;
  workspaceId?: string;
  recoveryCheckoutRoot?: string;
  recoveryToken?: string;
  attemptLocked: boolean;
  mode: RewindMode;
  onModeChange: (mode: RewindMode) => void;
  modeSwitchDisabled: boolean;
  allFilesLoaded: boolean;
  loadingRemainingFiles: boolean;
  onLoadRemainingFiles?: () => void;
  submitting: boolean;
  recoveringCheckout: boolean;
  error: SessionRewindErrorState | null;
  onRefreshPreview?: () => void;
  onRetryAttempt?: () => void;
  onRecoverCheckout?: () => void;
  onSwitchToConversationOnly?: () => void;
}

function deriveReadyBodyState(props: RewindReadyBodyProps) {
  const { preview, error, submitting, recoveringCheckout } = props;
  return {
    filesEligible: preview.fileRestoreEligible && preview.totalFilesToRestore > 0,
    turnLabel: preview.discardedTurns === 1 ? "turn" : "turns",
    messageLabel: preview.discardedMessages === 1 ? "message" : "messages",
    resolvedRecoveryRoot: preview.recoveryCheckoutRoot ?? props.recoveryCheckoutRoot,
    resolvedRecoveryToken: preview.recoveryToken ?? props.recoveryToken,
    controlsDisabled:
      preview.pendingInputs > 0 || submitting || recoveringCheckout || props.modeSwitchDisabled,
    showPreviewRecoveryPanel:
      preview.fileRestoreIneligibleReason === "recovery_incomplete" &&
      !(error?.canRecoverCheckout === true && !error.attemptLocked),
    recoveryHandler: props.attemptLocked ? undefined : props.onRecoverCheckout,
  };
}

export function RewindReadyBody(props: RewindReadyBodyProps) {
  const { preview, mode, error, attemptLocked, submitting, recoveringCheckout } = props;
  const state = deriveReadyBodyState(props);

  return (
    <div className="flex flex-col gap-4">
      <p className="text-small-body text-fg-2 tabular-nums" data-testid="rewind-impact-summary">
        Discard{" "}
        <span className="font-medium text-fg">
          {preview.discardedTurns} {state.turnLabel}
        </span>{" "}
        ({preview.discardedMessages} {state.messageLabel}) from here onward.
      </p>

      <RewindTurnStatusBanner preview={preview} />

      {error ? (
        <RewindErrorAlert
          error={error}
          onRecoverCheckout={state.recoveryHandler}
          onRefreshPreview={props.onRefreshPreview}
          onRetryAttempt={props.onRetryAttempt}
          onSwitchToConversationOnly={props.onSwitchToConversationOnly}
          recoveringCheckout={recoveringCheckout}
          recoveryCheckoutRoot={props.recoveryCheckoutRoot}
          recoveryToken={props.recoveryToken}
          submitting={submitting}
          workspaceId={props.workspaceId}
        />
      ) : null}

      <RewindScopeToggle
        controlsDisabled={state.controlsDisabled}
        filesEligible={state.filesEligible}
        mode={mode}
        onModeChange={props.onModeChange}
      />

      <RewindFileEligibilityNotice
        mode={mode}
        onRecoverCheckout={state.recoveryHandler}
        preview={preview}
        recoveringCheckout={recoveringCheckout}
        recoveryDisabled={submitting || attemptLocked}
        resolvedRecoveryRoot={state.resolvedRecoveryRoot}
        resolvedRecoveryToken={state.resolvedRecoveryToken}
        showPreviewRecoveryPanel={state.showPreviewRecoveryPanel}
        workspaceId={props.workspaceId}
      />

      {mode === "files" && state.filesEligible ? (
        <RewindFilesSection
          allFilesLoaded={props.allFilesLoaded}
          loadingRemainingFiles={props.loadingRemainingFiles}
          onLoadRemainingFiles={props.onLoadRemainingFiles}
          preview={preview}
        />
      ) : null}
    </div>
  );
}
