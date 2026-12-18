import { useState, type ReactNode, type Ref } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  Spinner,
  StateGlyph,
  TopbarOverflowIcon,
} from "@compozy/ui";
import { Bot, Check, FileDiff, History, Info, MessagesSquare } from "@compozy/ui/icons";

import type { ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import type { UseSessionTopbarSlotInput } from "../hooks/session-topbar-actions";
import { sessionHasFileRoot } from "../lib/session-file-root";
import { SESSION_MENU_ACTIONS } from "../lib/session-menu-actions";
import { sessionProcessPorts, sessionRunningProcesses } from "../lib/session-processes";
import { AlwaysOnAgentMenu } from "./always-on/always-on-agent-menu";
import { SessionMarkSeenAction } from "./session-mark-seen-action";
import { SessionOriginPill } from "./session-origin-pill";
import { SessionStopDialog } from "./session-primary-action";
import {
  SessionRemoteTopbarActions,
  type RemoteSessionHeaderControls,
} from "./session-remote-topbar-actions";
import { SessionWorktreeBindingChip } from "./session-worktree-binding-chip";

interface SessionActionsMenuProps {
  input: UseSessionTopbarSlotInput;
  triggerRef: Ref<HTMLButtonElement>;
  instance?: AgentInstancePayload;
  computerId: ComputerId;
  computer: ReactNode;
  remote: RemoteSessionHeaderControls | null;
  canStop: boolean;
  canReadFiles: boolean;
  worktreeBlocked: boolean;
  transportBusy: boolean;
  title: string;
  project: string;
  agent: string;
  linkedWork: ReactNode;
  prNumber?: number;
}

function SessionDetails({
  input,
  title,
  project,
  agent,
  computer,
  linkedWork,
}: SessionActionsMenuProps) {
  const { session, worktreeBinding, origin } = input;
  return (
    <SheetContent side="right" className="w-full gap-0 sm:max-w-sm" aria-describedby={undefined}>
      <SheetHeader className="border-b border-line">
        <SheetTitle>Session details</SheetTitle>
      </SheetHeader>
      <div className="flex min-h-0 flex-col divide-y divide-line overflow-y-auto text-small-body">
        <section className="flex flex-col gap-3 p-4">
          <p className="text-body font-medium wrap-anywhere">{title}</p>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-3">
            <dt className="text-muted-foreground">{session.workspace_id ? "Project" : "Scope"}</dt>
            <dd className="wrap-anywhere">{project}</dd>
            <dt className="text-muted-foreground">Agent</dt>
            <dd className="flex min-w-0 flex-col items-start gap-1 wrap-anywhere">
              {agent}
              {origin && (
                <SessionOriginPill origin={origin} onOpenSource={input.onOpenOriginSource} />
              )}
            </dd>
            <dt className="text-muted-foreground">Computer</dt>
            <dd className="min-w-0 wrap-anywhere">{computer}</dd>
          </dl>
        </section>
        {(linkedWork || session.branch || worktreeBinding) && (
          <section className="flex min-w-0 flex-col items-start gap-2 p-4">
            {linkedWork && (
              <>
                <p className="text-muted-foreground">Linked work</p>
                {linkedWork}
              </>
            )}
            {session.branch && (
              <>
                <p className="text-muted-foreground">Branch</p>
                <span className="max-w-full font-mono text-meta select-text wrap-anywhere">
                  {session.branch}
                </span>
              </>
            )}
            {worktreeBinding && (
              <>
                <p className="text-muted-foreground">Worktree</p>
                <SessionWorktreeBindingChip {...worktreeBinding} />
              </>
            )}
          </section>
        )}
      </div>
    </SheetContent>
  );
}

function SideChatsItem({
  control,
  disabled,
}: {
  control: NonNullable<UseSessionTopbarSlotInput["sideChatsControl"]>;
  disabled: boolean;
}) {
  const { attention, count, name, onToggle, open, shortcut, testId } = control;
  return (
    <DropdownMenuItem
      aria-label={name}
      data-testid={testId}
      disabled={disabled}
      onClick={onToggle}
      aria-description={shortcut}
      data-state={open ? "open" : "closed"}
    >
      <MessagesSquare aria-hidden />
      {name}
      {attention && (
        <StateGlyph
          state="attention"
          size="sm"
          label="Needs attention"
          data-testid={testId + "-attention"}
        />
      )}
      {count > 0 && (
        <span
          data-testid={testId + "-count"}
          className="ml-auto text-muted-foreground tabular-nums"
        >
          {count}
        </span>
      )}
      {open && <Check aria-hidden className="ml-auto" />}
    </DropdownMenuItem>
  );
}

export function SessionActionsMenu(props: SessionActionsMenuProps) {
  const {
    input,
    instance,
    computerId,
    canStop,
    canReadFiles,
    worktreeBlocked,
    remote,
    transportBusy,
    prNumber,
  } = props;
  const { session, sideChatsControl, reviewOpen, inspectorOpen } = input;
  const [details, setDetails] = useState(false);
  const [confirmStop, setConfirmStop] = useState(false);
  const processes = sessionRunningProcesses(session);
  const StopIcon = input.isStopping ? Spinner : SESSION_MENU_ACTIONS.stop.icon;
  const attention =
    session.attention_dismissible ||
    sideChatsControl?.attention ||
    (instance && input.companionAttention);
  const showContext = instance ? inspectorOpen : input.composerContextControl === false;
  const showReview = instance ? reviewOpen : canReadFiles;
  const showSideChats =
    !instance &&
    session.archived_at === null &&
    input.composerContextControl !== false &&
    sideChatsControl;
  const stop = () => {
    if (input.hasLiveGoal !== false || processes > 0) setConfirmStop(true);
    else input.onStop();
  };
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              ref={props.triggerRef}
              variant="quiet"
              size="icon-sm"
              className="relative"
              aria-label={instance ? instance.label + " actions" : "More session actions"}
              data-testid="session-actions-trigger"
            />
          }
        >
          <TopbarOverflowIcon aria-hidden />
          {attention && (
            <span
              aria-label="Needs attention"
              className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn"
            />
          )}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" aria-label="Session actions" className="w-60">
          <DropdownMenuGroup>
            <DropdownMenuLabel>Session</DropdownMenuLabel>
            {showReview && (
              <DropdownMenuItem
                data-testid="session-review-toggle"
                disabled={!reviewOpen && (remote?.disabled || worktreeBlocked)}
                onClick={input.onReviewToggle}
                data-state={reviewOpen ? "open" : "closed"}
              >
                <FileDiff aria-hidden />
                Changes{reviewOpen && <Check aria-hidden className="ml-auto" />}
              </DropdownMenuItem>
            )}
            {showSideChats && (
              <SideChatsItem
                control={showSideChats}
                disabled={Boolean(remote?.disabled) && !showSideChats.open}
              />
            )}
            {showContext && (
              <DropdownMenuItem
                data-testid="session-inspector-toggle"
                aria-label={inspectorOpen ? "Close context sidebar" : "Open context sidebar"}
                onClick={input.onInspectorToggle}
              >
                <History aria-hidden />
                Context{inspectorOpen && <Check aria-hidden className="ml-auto" />}
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onClick={() => setDetails(true)}>
              <Info aria-hidden />
              Session details{prNumber ? " · #" + prNumber : ""}
            </DropdownMenuItem>
            <SessionMarkSeenAction session={session} />
          </DropdownMenuGroup>
          <SessionRemoteTopbarActions
            remote={remote}
            hasFileRoot={sessionHasFileRoot(session.workspace_id)}
          />
          {instance && <AlwaysOnAgentMenu instance={instance} computerId={computerId} />}
          {instance && input.onCompanionToggle && (
            <DropdownMenuItem
              data-testid="session-companion-toggle"
              data-state={input.companionOpen ? "open" : "closed"}
              onClick={input.onCompanionToggle}
            >
              <Bot aria-hidden />
              Companion
              {input.companionAttention && (
                <StateGlyph
                  label="Needs attention"
                  state="attention"
                  size="sm"
                  data-testid="session-companion-toggle-attention"
                />
              )}
              {Boolean(input.companionCount) && (
                <span data-testid="session-companion-toggle-count" className="ml-auto tabular-nums">
                  {input.companionCount}
                </span>
              )}
              {input.companionOpen && <Check aria-hidden className="ml-auto" />}
            </DropdownMenuItem>
          )}
          {canStop && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                data-testid="stop-button"
                disabled={transportBusy || input.isStopping || input.isUnarchiving}
                onClick={stop}
              >
                <StopIcon aria-hidden />
                {SESSION_MENU_ACTIONS.stop.label}
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <Sheet open={details} onOpenChange={setDetails}>
        <SessionDetails {...props} />
      </Sheet>
      {canStop && (
        <SessionStopDialog
          open={confirmStop}
          onOpenChange={setConfirmStop}
          hasLiveGoal={input.hasLiveGoal}
          runningProcesses={processes}
          processPorts={sessionProcessPorts(session)}
          onStop={input.onStop}
        />
      )}
    </>
  );
}
