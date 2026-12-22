import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  Eyebrow,
  Icon,
} from "@compozy/ui";

import { useAttentionJump } from "../hooks/use-attention-jump";
import { OsSessionsDeriveHost } from "./os-sessions-derive-host";
import {
  type SessionLifecycleActionHandlers,
  SessionList,
  type SessionListTarget,
  type SessionPayload,
  useSessionSidebarState,
  type SessionListViewModel,
  type SessionCreateOpenOptions,
  subagentRevealStore,
} from "@/systems/session";

export interface OsSessionsModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dismissalBlocked?: boolean;
  sessions: readonly SessionPayload[];
  disconnected: boolean;
  /** Breadth, order, and widened workspace groups — owned by the shell, not fetched here. */
  view: SessionListViewModel;
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  sessionActions: SessionLifecycleActionHandlers;
}

/** The catalog under the derive dialogs its rows open. Its host loads it on first open. */
export function OsSessionsCatalog({
  workspaceId,
  dismissalBlocked,
  onOpenChange,
  ...modal
}: OsSessionsModalProps & {
  /** The derive host's fallback workspace for a child without its own. */
  workspaceId: string | null;
}) {
  return (
    <OsSessionsDeriveHost workspaceId={workspaceId} onLanded={() => onOpenChange(false)}>
      {({ deriveOpen }) => (
        <OsSessionsModal
          {...modal}
          onOpenChange={onOpenChange}
          dismissalBlocked={dismissalBlocked || deriveOpen}
        />
      )}
    </OsSessionsDeriveHost>
  );
}

/**
 * Global sessions catalog (shell-level Dialog). Shares the session-list body —
 * including provenance threads — with the in-window sessions sidebar; chrome
 * matches ⌘K (portal, scrim, top offset).
 */
export function OsSessionsModal({
  open,
  onOpenChange,
  dismissalBlocked = false,
  sessions,
  disconnected,
  view,
  onNewSession,
  sessionActions,
}: OsSessionsModalProps) {
  const locale = useLocale();
  const jumpToSession = useAttentionJump();
  const { collapsedThreadIds, subagentThreadIds, setThreadBranch } = useSessionSidebarState();

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen && dismissalBlocked) return;
    onOpenChange(nextOpen);
  };

  const selectSession = (session: SessionListTarget) => {
    if (session.subagentId) {
      subagentRevealStore.trigger.requested({
        workspaceId: session.workspace_id ?? "",
        sessionId: session.id,
        subagentId: session.subagentId,
        ...(session.computerId ? { computerId: session.computerId } : {}),
      });
    }
    onOpenChange(false);
    jumpToSession({
      sessionId: session.id,
      agentName: session.agent_name,
      workspaceId: session.workspace_id ?? "",
      ...(session.computerId ? { computerId: session.computerId } : {}),
    });
  };
  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        unframed
        showCloseButton={false}
        data-testid="os-sessions-modal"
        className="top-[9vh] flex h-[min(var(--height-modal-md),70vh)] max-h-[70vh] w-full translate-y-0 flex-col overflow-hidden shell-wide:top-[16vh] sm:w-detail-inspector-inline sm:max-w-none"
      >
        <DialogTitle className="sr-only">{m.shell_sessions({}, { locale })}</DialogTitle>
        <DialogDescription className="sr-only">
          {m.shell_filter_sessions_and_open_one_in_the_current({}, { locale })}
        </DialogDescription>
        <SessionList
          view={view}
          sessions={sessions}
          disconnected={disconnected}
          collapsedThreadIds={collapsedThreadIds}
          subagentThreadIds={subagentThreadIds}
          onThreadBranchChange={setThreadBranch}
          onSelectSession={selectSession}
          onNewSession={onNewSession}
          sessionActions={sessionActions}
          testIdPrefix="os-sessions-modal"
          header={visibleCount => (
            <div className="flex items-center gap-2 px-3 pt-3 pb-1.5">
              <Eyebrow className="min-w-0 flex-1 text-subtle">
                {m.shell_sessions({}, { locale })}{" "}
                {visibleCount !== null ? (
                  <span className="ml-1 text-faint">{visibleCount}</span>
                ) : null}
              </Eyebrow>
              <Button
                type="button"
                variant="quiet"
                size="icon-sm"
                aria-label={m.shell_close_sessions({}, { locale })}
                onClick={() => handleOpenChange(false)}
              >
                <Icon as={X} size="sm" />
              </Button>
            </div>
          )}
        />
      </DialogContent>
    </Dialog>
  );
}
