"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Activity } from "react";
import type { components } from "@compozy/client";
import { TerminalWindowHostContext } from "../hooks/use-terminal-window-host";
import type { TerminalEngineLoader } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import type { TerminalAttachmentSocketFactory } from "../hooks/use-terminal-attachment";
import { useCompactTerminalWindow } from "../hooks/use-compact-terminal-window";
import { useTerminalWindowAppState } from "../hooks/use-terminal-window-app-state";
import { terminalRun } from "../lib/terminal-run";
import { terminalInstanceKey } from "../lib/terminal-scope-key";
import type { TerminalInfo, TerminalInputRequest, TerminalResolvedInputRequest } from "../types";
import { TerminalEmptyState, TerminalNotFoundState } from "./terminal-empty-states";
import type { TerminalRecordingState } from "./terminal-header";
import { TerminalJournalHostChrome } from "./terminal-journal-host-chrome";
import { TerminalJournalHead } from "./terminal-journal-panel";
import { TerminalLimitDialog } from "./terminal-limit-dialog";
import { TerminalWindowSkeleton } from "./terminal-skeletons";
import type { TerminalOwnerSession, TerminalWindowActions } from "../lib/terminal-window-actions";
import { TerminalWindowBody } from "./terminal-window-body";

export type { TerminalWindowActions } from "../lib/terminal-window-actions";

const EMPTY_RESOLVED: readonly TerminalResolvedInputRequest[] = [];

type TerminalPrimarySurface =
  | { kind: "journal" }
  | { kind: "missing"; onOpenTerminal?: () => void; onViewJournal: () => void }
  | { kind: "resolving" }
  | { kind: "empty"; onOpenTerminal?: () => void }
  | { kind: "active" };

function resolveTerminalPrimarySurface({
  active,
  journalOpen,
  missingRequested,
  openJournal,
  openTerminal,
  resolving,
}: {
  active: TerminalInfo | null;
  journalOpen: boolean;
  missingRequested: boolean;
  openJournal: () => void;
  openTerminal?: () => void;
  resolving: boolean;
}): TerminalPrimarySurface {
  if (journalOpen) return { kind: "journal" };
  if (missingRequested) {
    return { kind: "missing", onOpenTerminal: openTerminal, onViewJournal: openJournal };
  }
  if (active !== null) return { kind: "active" };
  if (resolving) return { kind: "resolving" };
  return { kind: "empty", onOpenTerminal: openTerminal };
}

export interface TerminalWindowAppProps {
  appearance?: components["schemas"]["SettingsTerminalAppearancePayload"] | null;
  workspaceId: string;
  computerId?: ComputerId;
  /** Optional provenance chip rendered in the terminal head's status zone. */
  headerStatusExtra?: React.ReactNode;
  /** The session whose agent opened the terminal the route names. */
  owner?: TerminalOwnerSession;
  /** The project's display name, for the journal's identity row. */
  projectLabel?: string;
  profile: string;
  /** This browser's operator identity, exactly as the daemon names it. */
  viewerId: string | null;
  /** Token proving this browser owns `viewerId`. */
  viewerToken?: string | null;
  viewerWorkspaceId?: string | null;
  terminals: readonly TerminalInfo[];
  inputRequests: readonly TerminalInputRequest[];
  resolvedInputRequests?: readonly TerminalResolvedInputRequest[];
  /** Terminal id → title, for stacked questions that must name their origin. */
  inputRequestTitles?: ReadonlyMap<string, string>;
  /** The host runs this keystroke from the terminal, so the grid releases it. */
  isHostShortcut?: (event: KeyboardEvent) => boolean;
  /** The per-project cap, from `[terminal].max_per_workspace`. Absent until loaded. */
  limit?: number;
  /** `[terminal].exit_retention` in milliseconds. Omit when unknown. */
  exitRetentionMs?: number;
  /** `[terminal].detached_ttl`, already phrased when known. */
  detachedTtl?: string;
  /** Aggregate profile reads cannot mutate terminals owned by another profile. */
  readOnly?: boolean;
  recordings?: Readonly<Record<string, TerminalRecordingState>>;
  /** Pipe terminals render captured output rather than a live stream. */
  pipeOutput?: Readonly<Record<string, { lines: readonly string[]; firstLineNumber: number }>>;
  journal: React.ReactNode;
  /** The PTY the host route named. Isolated windows omit this. */
  requestedTerminalId?: string | null;
  /** Terminal ids other OS windows already show; the resolver never adopts them. */
  windowedTerminalIds?: ReadonlySet<string>;
  /** The route arrived asking for a fresh terminal; the resolver never adopts. */
  createIntent?: boolean;
  /** The catalog is fetched for this mount; the resolver waits for it. */
  resolveReady?: boolean;
  /** Reveals the journal. The host unlocks its fetch on first open. */
  onViewJournal?: () => void;
  /** The journal overlay is no longer the surface being read. */
  onLeaveJournal?: () => void;
  actions: TerminalWindowActions;
  socketFactory?: TerminalAttachmentSocketFactory;
  /** Replaces the emulator. Tests and playback harnesses only. */
  engineLoader?: TerminalEngineLoader;
  /**
   * The OS window already hosts identity in its topbar. Isolated tests leave
   * this off so the in-app head remains the assertion surface.
   */
  hostChrome?: boolean;
}

/**
 * The Terminal app's window body: one terminal per OS window.
 *
 * The OS window deck is the only tab strip; this component owns the terminal
 * the route names, the journal overlay on top of it, and the edge states. The
 * journal stays mounted while hidden so its scroll and selection survive.
 */
export function TerminalWindowApp(props: TerminalWindowAppProps) {
  return (
    <TerminalWindowHostContext value={props}>
      <TerminalWindowSurface {...props} />
    </TerminalWindowHostContext>
  );
}

function TerminalWindowSurface({
  workspaceId,
  computerId,
  headerStatusExtra,
  owner,
  projectLabel,
  profile,
  viewerId,
  viewerToken,
  viewerWorkspaceId,
  terminals,
  inputRequests,
  resolvedInputRequests = EMPTY_RESOLVED,
  inputRequestTitles,
  isHostShortcut,
  limit,
  exitRetentionMs,
  detachedTtl,
  readOnly = false,
  recordings,
  pipeOutput,
  journal,
  requestedTerminalId,
  windowedTerminalIds,
  createIntent,
  resolveReady,
  onViewJournal,
  onLeaveJournal,
  actions,
  socketFactory,
  engineLoader,
  hostChrome = false,
}: TerminalWindowAppProps) {
  const { rootRef, compact, narrow } = useCompactTerminalWindow();
  const {
    active,
    activeProfile,
    journalOpen,
    openJournal,
    closeJournal,
    destinationTerminals,
    limitOpen,
    missingRequested,
    resolving,
    openTerminal,
    setLimitOpen,
    closeLimitTerminal,
  } = useTerminalWindowAppState({
    workspaceId,
    profile,
    computerId,
    terminals,
    limit,
    readOnly,
    actions,
    requestedTerminalId,
    windowedTerminalIds,
    createIntent,
    resolveReady,
    onViewJournal,
    onLeaveJournal,
  });
  const primarySurface = resolveTerminalPrimarySurface({
    active,
    journalOpen,
    missingRequested,
    openJournal,
    openTerminal,
    resolving,
  });

  return (
    <div
      className="flex min-h-0 flex-1 flex-col bg-terminal-bg"
      data-testid="terminal-window"
      ref={rootRef}
    >
      <Activity mode={journalOpen ? "visible" : "hidden"}>
        <div className="flex min-h-0 flex-1 flex-col">
          <TerminalJournalHostChrome
            hostChrome={hostChrome && journalOpen}
            onBack={closeJournal}
            projectLabel={projectLabel}
          />
          {hostChrome ? null : (
            <TerminalJournalHead onBack={closeJournal} projectLabel={projectLabel} />
          )}
          {journal}
        </div>
      </Activity>
      <TerminalPrimarySurfaceView focused={actions.focused === true} surface={primarySurface}>
        {active ? (
          <TerminalWindowBody
            actions={{ ...actions, onOpenTerminal: openTerminal }}
            compact={compact}
            computerId={computerId}
            detachedTtl={detachedTtl}
            engineLoader={engineLoader}
            exitRetentionMs={exitRetentionMs}
            headerStatusExtra={headerStatusExtra}
            hostChrome={hostChrome}
            inputRequestTitles={inputRequestTitles}
            inputRequests={inputRequests.filter(request => request.terminal_id === active.id)}
            isHostShortcut={isHostShortcut}
            resolvedInputRequests={resolvedInputRequests.filter(
              request => request.terminal_id === active.id
            )}
            // Keyed by the full scoped identity: the same terminal id under a
            // different computer or profile is a different terminal, and must not inherit
            // the previous one's in-flight confirmation.
            key={terminalInstanceKey(
              workspaceId,
              activeProfile,
              active.id,
              computerId,
              terminalRun(active)
            )}
            onLimitReached={limit === undefined ? undefined : () => setLimitOpen(true)}
            onViewJournal={openJournal}
            pipeOutput={pipeOutput?.[active.id]}
            profile={activeProfile}
            readOnly={readOnly}
            recording={recordings?.[active.id] ?? null}
            socketFactory={socketFactory}
            terminal={active}
            terminalCount={destinationTerminals.length}
            limit={limit}
            narrow={narrow}
            owner={active.id === requestedTerminalId ? owner : undefined}
            viewerId={viewerId}
            viewerToken={viewerToken}
            viewerWorkspaceId={viewerWorkspaceId}
            workspaceId={workspaceId}
          />
        ) : null}
      </TerminalPrimarySurfaceView>
      {!readOnly && limit !== undefined ? (
        <TerminalLimitDialog
          limit={limit}
          onCloseTerminal={closeLimitTerminal}
          onOpenChange={setLimitOpen}
          onOpenSettings={actions.onOpenSettings}
          open={limitOpen}
          terminals={destinationTerminals}
        />
      ) : null}
    </div>
  );
}

function TerminalPrimarySurfaceView({
  children,
  focused,
  surface,
}: {
  children: React.ReactNode;
  focused: boolean;
  surface: TerminalPrimarySurface;
}) {
  const locale = useLocale();

  switch (surface.kind) {
    case "journal":
      return null;
    case "missing":
      return (
        <TerminalNotFoundState
          onOpenTerminal={surface.onOpenTerminal}
          onViewJournal={surface.onViewJournal}
        />
      );
    case "resolving":
      return <TerminalWindowSkeleton label={m.terminal_opening_a_terminal({}, { locale })} />;
    case "empty":
      return <TerminalEmptyState focused={focused} onOpenTerminal={surface.onOpenTerminal} />;
    case "active":
      return children;
  }
}
