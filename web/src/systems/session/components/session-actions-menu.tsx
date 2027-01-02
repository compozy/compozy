import { canMarkSeen, familyNeedsYou } from "../lib/session-seen";
import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { sessionDescendantsOptions } from "../lib/query-options";
import { isLiveChild } from "../lib/session-tree";
import { reportActionError } from "../hooks/session-lifecycle-helpers";
import { useState, type ReactNode, type Ref } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  Spinner,
  StateGlyph,
  TopbarOverflowIcon,
} from "@compozy/ui";
import { Bot, Check, Copy, FileDiff, History, Info, MessagesSquare } from "@compozy/ui/icons";

import type { ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import type { UseSessionTopbarSlotInput } from "../hooks/session-topbar-actions";
import { sessionHasFileRoot } from "../lib/session-file-root";
import { copySessionText } from "../lib/session-copy";
import { sessionMenuActions } from "../lib/session-menu-actions";
import { sessionPlacementView } from "../lib/session-placement";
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
  canOperate: boolean;
  canReadFiles: boolean;
  worktreeBlocked: boolean;
  title: string;
  project: string;
  agent: string;
  linkedWork: ReactNode;
  prNumber?: number;
}

type SessionDetailsProps = Pick<
  SessionActionsMenuProps,
  "input" | "title" | "project" | "agent" | "computer" | "linkedWork"
>;

function DetailsRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="col-span-full grid grid-cols-subgrid items-center">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </div>
  );
}

/** The **Session details** sheet: the parts that the topbar clips, and why Auto chose the computer. */
export function SessionDetails({
  input,
  title,
  project,
  agent,
  computer,
  linkedWork,
}: SessionDetailsProps) {
  const locale = useLocale();

  const { session, origin } = input;
  const placement = sessionPlacementView(session.placement, locale);
  return (
    <SheetContent side="right" className="w-full gap-0 sm:max-w-sm" aria-describedby={undefined}>
      <SheetHeader className="border-b border-line">
        <SheetTitle>{m.composer_session_details({}, { locale })}</SheetTitle>
      </SheetHeader>
      <div className="flex min-h-0 flex-col divide-y divide-line overflow-y-auto text-small-body">
        <section className="flex flex-col gap-3 p-4">
          <p className="text-body font-medium wrap-anywhere">{title}</p>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-3">
            <DetailsRow
              label={
                session.workspace_id
                  ? m.composer_project({}, { locale })
                  : m.composer_scope({}, { locale })
              }
            >
              {project}
            </DetailsRow>
            <DetailsRow label={m.composer_agent({}, { locale })}>
              <span className="flex min-w-0 flex-col items-start gap-1">
                {agent}
                {origin && (
                  <SessionOriginPill origin={origin} onOpenSource={input.onOpenOriginSource} />
                )}
              </span>
            </DetailsRow>
            <DetailsRow label={m.composer_computer({}, { locale })}>{computer}</DetailsRow>
            {placement && (
              <div className="col-span-full flex flex-col gap-1" data-testid="ledger-placement">
                <dt className="text-muted-foreground">{placement.label}</dt>
                <dd className="wrap-anywhere">{placement.reason}</dd>
                {placement.details && (
                  <dd
                    className="text-eyebrow wrap-anywhere text-muted-foreground"
                    data-testid="ledger-placement-details"
                    title={placement.detailsTitle}
                  >
                    {placement.details}
                  </dd>
                )}
              </div>
            )}
          </dl>
        </section>
        <WorkDetails input={input} linkedWork={linkedWork} />
      </div>
    </SheetContent>
  );
}

/** One glyph for the side chats' state: needs you, then working, then an unread reply. */
function SideChatsStatus({
  control,
}: {
  control: NonNullable<UseSessionTopbarSlotInput["sideChatsControl"]>;
}) {
  const locale = useLocale();

  const { attention, runningCount, testId, unreadCount } = control;
  if (attention) {
    return (
      <StateGlyph
        data-testid={testId + "-attention"}
        label={m.composer_needs_attention({}, { locale })}
        size="sm"
        state="attention"
      />
    );
  }
  if (runningCount > 0) {
    return (
      <StateGlyph
        data-testid={testId + "-running"}
        label={m.composer_working({}, { locale })}
        size="sm"
        state="running"
      />
    );
  }
  if (unreadCount > 0) {
    return (
      <span
        aria-label={m.composer_unread_reply({}, { locale })}
        className="size-1.5 rounded-full bg-fg-strong"
        data-testid={testId + "-unread"}
        role="img"
      />
    );
  }
  return null;
}

function SideChatsItem({
  control,
  disabled,
}: {
  control: NonNullable<UseSessionTopbarSlotInput["sideChatsControl"]>;
  disabled: boolean;
}) {
  const { count, name, onToggle, open, shortcut, testId } = control;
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
      <span>{name}</span>
      <span className="ml-auto flex items-center gap-1.5">
        <SideChatsStatus control={control} />
        {count > 0 && (
          <span
            data-testid={testId + "-count"}
            className="font-mono text-micro text-muted-foreground tabular-nums"
          >
            {count}
          </span>
        )}
        {open && <Check aria-hidden className="size-3.5" />}
      </span>
      {shortcut ? <DropdownMenuShortcut>{shortcut}</DropdownMenuShortcut> : null}
    </DropdownMenuItem>
  );
}

export function SessionActionsMenu(props: SessionActionsMenuProps) {
  const locale = useLocale();

  const { input, instance, computerId, canStop, remote } = props;
  const { session } = input;
  const [details, setDetails] = useState(false);
  const [childCount, setChildCount] = useState<number | null>(null);
  if (!canStop && childCount !== null) setChildCount(null);
  const processes = sessionRunningProcesses(session);
  const StopIcon = input.isStopping ? Spinner : sessionMenuActions(locale).stop.icon;
  const client = useQueryClient();
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- This reads the live children through the query cache. The stop action owns its invalidation.
  const children = useMutation({
    mutationFn: () =>
      client.fetchQuery({ ...sessionDescendantsOptions(session, computerId), retry: false }),
    onError: error => reportActionError("stop", error, locale),
  });
  const stop = () =>
    children.mutate(undefined, {
      onSuccess: rows => {
        const count = rows.filter(isLiveChild).length + (input.sideChatsControl?.runningCount ?? 0);
        if (input.hasLiveGoal !== false || processes > 0 || count > 0) setChildCount(count);
        else input.onStop();
      },
      // The daemon stops the bound children itself, so an unread tree cannot hold a stop.
      onError: () => setChildCount(0),
    });
  return (
    <>
      <DropdownMenu>
        <ActionTrigger {...props} />
        <DropdownMenuContent
          align="end"
          aria-label={m.composer_session_actions({}, { locale })}
          className="w-60"
        >
          <SessionItems {...props} onDetails={() => setDetails(true)} />
          <SessionRemoteTopbarActions
            remote={remote}
            hasFileRoot={sessionHasFileRoot(session.workspace_id)}
          />
          {instance && props.canOperate && (
            <AlwaysOnAgentMenu instance={instance} computerId={computerId} />
          )}
          {instance && <CompanionItem input={input} />}
          {canStop && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                data-testid="stop-button"
                disabled={children.isPending || input.isStopping || input.isUnarchiving}
                onClick={stop}
              >
                <StopIcon aria-hidden />
                {sessionMenuActions(locale).stop.label}
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <Sheet open={details} onOpenChange={setDetails}>
        <SessionDetails {...props} />
      </Sheet>
      {canStop && childCount !== null && (
        <SessionStopDialog
          open
          childCount={childCount}
          onOpenChange={open => {
            if (!open) setChildCount(null);
          }}
          hasLiveGoal={input.hasLiveGoal}
          runningProcesses={processes}
          processPorts={sessionProcessPorts(session)}
          onStop={input.onStop}
        />
      )}
    </>
  );
}

function WorkDetails({
  input,
  linkedWork,
}: {
  input: UseSessionTopbarSlotInput;
  linkedWork: ReactNode;
}) {
  const locale = useLocale();

  const { session, worktreeBinding } = input;
  const lead = input.linkedWork.lead;
  const branchInMenu =
    linkedWork &&
    (lead
      ? input.linkedWork.count.total === 1 && !lead.pull_request && lead.branch === session.branch
      : !session.pull_request);
  const branch = branchInMenu ? undefined : session.branch;
  if (!linkedWork && !branch && !worktreeBinding) return null;
  return (
    <section className="flex min-w-0 flex-col items-start gap-2 p-4">
      {linkedWork && (
        <>
          <p className="text-muted-foreground">
            {branchInMenu
              ? m.composer_branch({}, { locale })
              : m.composer_linked_work({}, { locale })}
          </p>
          {linkedWork}
        </>
      )}
      {branch && (
        <div className="flex w-full items-center gap-2">
          <div className="min-w-0 flex-1">
            <p className="mb-1 text-muted-foreground">{m.composer_branch({}, { locale })}</p>
            <span className="font-mono text-meta select-text wrap-anywhere">{branch}</span>
          </div>
          <Button
            variant="quiet"
            size="icon-sm"
            aria-label={m.composer_copy_branch_name({}, { locale })}
            onClick={() => void copySessionText(branch, "Branch name")}
          >
            <Copy aria-hidden />
          </Button>
        </div>
      )}
      {worktreeBinding && (
        <>
          <p className="text-muted-foreground">{m.composer_worktree({}, { locale })}</p>
          <SessionWorktreeBindingChip {...worktreeBinding} />
        </>
      )}
    </section>
  );
}
function ActionTrigger(props: SessionActionsMenuProps) {
  const locale = useLocale();

  const { input, instance } = props;
  const { session, sideChatsControl } = input;
  const attention =
    (props.canOperate && (canMarkSeen(session) || familyNeedsYou(session))) ||
    sideChatsControl?.attention ||
    (instance && input.companionAttention);

  return (
    <DropdownMenuTrigger
      render={
        <Button
          ref={props.triggerRef}
          variant="quiet"
          size="icon-sm"
          className="relative"
          aria-label={
            instance
              ? instance.label + m.composer_actions({}, { locale })
              : m.composer_more_session_actions({}, { locale })
          }
          aria-description={attention ? m.composer_needs_attention({}, { locale }) : undefined}
          data-testid="session-actions-trigger"
        />
      }
    >
      <TopbarOverflowIcon aria-hidden />
      {attention && (
        <span aria-hidden className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn" />
      )}
    </DropdownMenuTrigger>
  );
}
function sessionItems({ input, instance, canReadFiles }: SessionActionsMenuProps) {
  const { session, inspectorOpen, reviewOpen, sideChatsControl } = input;
  const showContext = instance ? inspectorOpen : input.composerContextControl === false;
  const showReview = instance ? reviewOpen : canReadFiles;
  const showSideChats =
    !instance &&
    session.archived_at === null &&
    input.composerContextControl !== false &&
    sideChatsControl;

  return { showContext, showReview, showSideChats };
}
function SessionItems(props: SessionActionsMenuProps & { onDetails: () => void }) {
  const locale = useLocale();

  const { input, canOperate, remote, worktreeBlocked, prNumber, onDetails } = props;
  const { session, reviewOpen, inspectorOpen } = input;
  const { showContext, showReview, showSideChats } = sessionItems(props);
  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{m.composer_session({}, { locale })}</DropdownMenuLabel>
      {showReview && (
        <DropdownMenuItem
          data-testid="session-review-toggle"
          disabled={!reviewOpen && (remote?.disabled || worktreeBlocked)}
          onClick={input.onReviewToggle}
          data-state={reviewOpen ? "open" : "closed"}
        >
          <FileDiff aria-hidden />
          {m.composer_changes({}, { locale })}
          {reviewOpen && <Check aria-hidden className="ml-auto" />}
        </DropdownMenuItem>
      )}
      {showSideChats && (
        <SideChatsItem control={showSideChats} disabled={!canOperate && !showSideChats.open} />
      )}
      {showContext && (
        <DropdownMenuItem
          data-testid="session-inspector-toggle"
          aria-label={
            inspectorOpen
              ? m.composer_close_context_sidebar({}, { locale })
              : m.composer_open_context_sidebar({}, { locale })
          }
          onClick={input.onInspectorToggle}
        >
          <History aria-hidden />
          {m.composer_context({}, { locale })}
          {inspectorOpen && <Check aria-hidden className="ml-auto" />}
        </DropdownMenuItem>
      )}
      <DropdownMenuItem onClick={onDetails}>
        <Info aria-hidden />
        {m.composer_session_details({}, { locale })}
        {prNumber ? " · #" + prNumber : ""}
      </DropdownMenuItem>
      {canOperate && (canMarkSeen(session) || familyNeedsYou(session)) && (
        <SessionMarkSeenAction session={session} />
      )}
    </DropdownMenuGroup>
  );
}
function CompanionItem({ input }: { input: UseSessionTopbarSlotInput }) {
  const locale = useLocale();

  if (!input.onCompanionToggle) return null;
  return (
    <DropdownMenuItem
      data-testid="session-companion-toggle"
      data-state={input.companionOpen ? "open" : "closed"}
      onClick={input.onCompanionToggle}
    >
      <Bot aria-hidden />
      {m.composer_companion({}, { locale })}
      {input.companionAttention && (
        <StateGlyph
          label={m.composer_needs_attention({}, { locale })}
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
  );
}
