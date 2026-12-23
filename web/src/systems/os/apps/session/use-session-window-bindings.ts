import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { findComputerById, useComputers } from "@/systems/computers";
import { sessionTreeRootId, useSessionTopbarSlot, type SessionPayload } from "@/systems/session";

import { useShortcutActionLabel } from "./hooks/use-shortcut-action-label";

/** What the computer that runs the session lets this client do. */
export function useRemoteSessionGuard() {
  const computerId = useCurrentComputerId();
  const isRemote = isRemoteComputerId(computerId);
  const computers = useComputers({ enabled: isRemote });
  const remoteComputer = isRemote ? findComputerById(computers.computers, computerId) : undefined;
  const scopes: readonly string[] = remoteComputer?.scopes ?? [];
  return {
    browserRead:
      !isRemote || scopes.includes("browsers:read") || scopes.includes("browsers:operate"),
    browserOperate: !isRemote || scopes.includes("browsers:operate"),
    // One scope covers the reads and the controls of another computer's terminals.
    terminalOperate: !isRemote || scopes.includes("terminal:operate"),
    remoteOfflineComputerName:
      isRemote && remoteComputer?.status === "offline" ? remoteComputer.name : null,
    remoteEntitlementPausedComputerName:
      isRemote && remoteComputer?.status === "needs_pro" ? remoteComputer.name : null,
  };
}

type SessionBrowserBinding = NonNullable<Parameters<typeof useSessionTopbarSlot>[0]["browser"]>;

type SessionTerminalBinding = NonNullable<Parameters<typeof useSessionTopbarSlot>[0]["terminal"]>;

interface SessionBindingInput<Binding> {
  enabled: boolean;
  guard: ReturnType<typeof useRemoteSessionGuard>;
  binding: Omit<Binding, "readOnly">;
  successorId: string | null | undefined;
  archivedAt: string | null | undefined;
}

function computerAnswers(guard: ReturnType<typeof useRemoteSessionGuard>): boolean {
  return !guard.remoteOfflineComputerName && !guard.remoteEntitlementPausedComputerName;
}

function buildSessionTerminalBinding({
  enabled,
  guard,
  binding,
  successorId,
  archivedAt,
}: SessionBindingInput<SessionTerminalBinding>): SessionTerminalBinding | undefined {
  if (!enabled || !guard.terminalOperate || !computerAnswers(guard)) return undefined;
  return { ...binding, readOnly: Boolean(successorId || archivedAt) };
}

function buildSessionBrowserBinding(
  input: SessionBindingInput<SessionBrowserBinding>
): SessionBrowserBinding | undefined {
  const { guard } = input;
  if (!input.enabled || !guard.browserRead || !computerAnswers(guard)) return undefined;
  const inactive = Boolean(input.successorId || input.archivedAt);
  return { ...input.binding, readOnly: !guard.browserOperate || inactive };
}

/** The apps that the session header opens beside the chat. An absent one shows no button. */
export function useSessionWindowBindings({
  windowId,
  session,
  workspaceId,
  guard,
  enabled,
  successorId,
}: {
  windowId: string;
  session: SessionPayload;
  workspaceId: string;
  guard: ReturnType<typeof useRemoteSessionGuard>;
  enabled: boolean;
  successorId: string | null | undefined;
}): { browser?: SessionBrowserBinding; terminal?: SessionTerminalBinding } {
  const computerId = useCurrentComputerId();
  const terminalShortcut = useShortcutActionLabel("session.terminal.toggle");
  const scope = { workspaceId, computerId, profile: session.profile_name };
  const state = { enabled, guard, successorId, archivedAt: session.archived_at };
  return {
    browser: buildSessionBrowserBinding({
      ...state,
      binding: {
        windowId,
        scope,
        sessionId: session.id,
        homeSessionId: sessionTreeRootId(session),
      },
    }),
    terminal: buildSessionTerminalBinding({
      ...state,
      binding: {
        windowId,
        scope,
        sessionId: session.id,
        worktreeId: session.worktree_id,
        shortcut: terminalShortcut ?? undefined,
      },
    }),
  };
}
