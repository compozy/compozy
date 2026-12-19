import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import {
  ArrowRightLeft,
  CornerDownRight,
  FolderGit2,
  Link2,
  MessageSquarePlus,
  MonitorUp,
  RotateCcw,
} from "@compozy/ui/icons";

import { CommandGroup, CommandItem, MonoId } from "@compozy/ui";

import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";
import { ownerFromRow } from "@/systems/profiles/lib/profile-scope";

import type { OsPaletteEntities, OsPaletteWorktreeResult } from "../hooks/use-os-palette-entities";
import { OS_APP_DESCRIPTORS } from "../lib/app-catalog";
import {
  paletteGroupClass,
  paletteGroupFollowClass,
  paletteRowClass,
} from "../lib/palette-view-inset";
import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";

const GROUP_CLASS = `${paletteGroupClass} ${paletteGroupFollowClass}`;

function EntityOverflow({ shown, total }: { shown: number; total: number }) {
  const locale = useLocale();
  if (total <= shown) return null;
  return (
    <div className="px-3 py-1 text-eyebrow text-faint">
      {m.shell_showing_of({ shown, total }, { locale })}
    </div>
  );
}

export interface OsPaletteEntitySectionsProps {
  entities: OsPaletteEntities;
  /** Destination mode offers sessions as tab targets and hides the rest. */
  destination: boolean;
  onOpenSession: (session: OsPaletteEntities["sessions"][number]) => void;
  onGoToTab: (windowId: string) => void;
  onSelectWorktree: (entry: OsPaletteWorktreeResult) => void;
  onLinkSession?: (sessionId: string) => void;
  onMoveSession?: (sessionId: string) => void;
  onNewSessionSameSetup?: (sessionId: string) => void;
  /** Opens the Continue on another computer dialog for the focused session. */
  onMoveToComputer?: (sessionId: string) => void;
  /** Opens the checkpoint rewind picker for the focused session (`session.rewind`). */
  onRewindSession?: (sessionId: string) => void;
}

interface ThisSessionCommand {
  row: string;
  label: string;
  icon: typeof Link2;
  sessionId: string;
  run: (sessionId: string) => void;
}

/** The focused session's commands the query reached: link, Move under…, same setup and move. */
function ThisSessionCommands({
  entities,
  onLinkSession,
  onMoveSession,
  onNewSessionSameSetup,
  onMoveToComputer,
  onRewindSession,
}: Pick<
  OsPaletteEntitySectionsProps,
  | "entities"
  | "onLinkSession"
  | "onMoveSession"
  | "onNewSessionSameSetup"
  | "onMoveToComputer"
  | "onRewindSession"
>) {
  const locale = useLocale();
  const candidates: (Omit<ThisSessionCommand, "sessionId" | "run"> & {
    sessionId: string | null | undefined;
    run: ((sessionId: string) => void) | undefined;
  })[] = [
    {
      row: "session-rewind",
      label: m.shell_rewind_to_checkpoint({}, { locale }),
      icon: RotateCcw,
      sessionId: entities.rewindSessionId,
      run: onRewindSession,
    },
    {
      row: "session-link",
      label: m.shell_link_a_pull_request_or_branch({}, { locale }),
      icon: Link2,
      sessionId: entities.linkSessionId,
      run: onLinkSession,
    },
    {
      row: "session-move-under",
      label: m.shell_move_under_another_session({}, { locale }),
      icon: CornerDownRight,
      sessionId: entities.moveSessionId,
      run: onMoveSession,
    },
    {
      row: "session-same-setup",
      label: m.shell_new_session_with_same_setup({}, { locale }),
      icon: MessageSquarePlus,
      sessionId: entities.sameSetupSessionId,
      run: onNewSessionSameSetup,
    },
    {
      row: "session-move-to-computer",
      label: m.shell_continue_on_another_computer({}, { locale }),
      icon: MonitorUp,
      sessionId: entities.moveToComputerSessionId,
      run: onMoveToComputer,
    },
  ];
  const commands = candidates.filter((command): command is ThisSessionCommand =>
    Boolean(command.sessionId && command.run)
  );
  if (commands.length === 0) return null;
  return (
    <CommandGroup
      className={GROUP_CLASS}
      data-testid="os-palette-section-session-link"
      heading={m.shell_this_session({}, { locale })}
    >
      {commands.map(({ row, label, icon: Icon, sessionId, run }) => (
        <CommandItem
          className={paletteRowClass}
          data-palette-row={row}
          data-testid={`os-palette-${row}`}
          forceMount
          key={row}
          value={row}
          onSelect={() => run(sessionId)}
        >
          <Icon aria-hidden="true" className="size-3.5 text-muted-foreground" />
          {label}
        </CommandItem>
      ))}
    </CommandGroup>
  );
}

/**
 * Sessions, open tabs and ready worktrees.
 *
 * These are entities rather than commands, so they live beside the registry
 * projection instead of inside it — but they share its row grammar and its
 * dispatch discipline: a session row lands through the shared attention jump,
 * never through a second `userOpen` of its own (BR-20).
 */
export function OsPaletteEntitySections({
  entities,
  destination,
  onOpenSession,
  onGoToTab,
  onSelectWorktree,
  onLinkSession,
  onMoveSession,
  onNewSessionSameSetup,
  onMoveToComputer,
  onRewindSession,
}: OsPaletteEntitySectionsProps) {
  const locale = useLocale();
  return (
    <>
      <ThisSessionCommands
        entities={entities}
        onLinkSession={onLinkSession}
        onMoveSession={onMoveSession}
        onMoveToComputer={onMoveToComputer}
        onNewSessionSameSetup={onNewSessionSameSetup}
        onRewindSession={onRewindSession}
      />
      {entities.sessions.length > 0 ? (
        <CommandGroup
          className={GROUP_CLASS}
          data-testid="os-palette-section-sessions"
          heading={m.shell_sessions({}, { locale })}
        >
          {entities.sessions.map(session => (
            <CommandItem
              className={paletteRowClass}
              data-palette-row={`session:${session.sessionId}`}
              data-testid={`os-palette-session-${session.sessionId}`}
              forceMount
              key={session.sessionId}
              value={`session:${session.sessionId}`}
              disabled={session.busy}
              aria-busy={session.busy || undefined}
              onSelect={() => {
                if (!session.busy) onOpenSession(session);
              }}
            >
              {session.owner === undefined ? (
                <OS_APP_DESCRIPTORS.session.icon className="size-3.5 text-muted-foreground" />
              ) : (
                <ProfileOwnerTag compact owner={session.owner} />
              )}
              <span className="min-w-0 truncate leading-none">{session.title}</span>
              <span className="ml-auto shrink-0 text-eyebrow text-subtle">
                <AgentIdentityLabel name={session.agentName} />
                {session.pullRequestLabel ? ` · ${session.pullRequestLabel}` : ""}
                {session.workspaceLabel ? ` · ${session.workspaceLabel}` : ""}
              </span>
            </CommandItem>
          ))}
          <EntityOverflow shown={entities.sessions.length} total={entities.sessionTotal} />
        </CommandGroup>
      ) : null}

      {destination || entities.tabs.length === 0 ? null : (
        <CommandGroup
          className={GROUP_CLASS}
          data-testid="os-palette-section-tabs"
          heading={m.shell_go_to_tab({}, { locale })}
        >
          {entities.tabs.map(tab => (
            <CommandItem
              className={paletteRowClass}
              data-palette-row={`tab:${tab.windowId}`}
              data-testid={`os-palette-tab-${tab.windowId}`}
              forceMount
              key={tab.windowId}
              value={`tab:${tab.windowId}`}
              onSelect={() => onGoToTab(tab.windowId)}
            >
              <ArrowRightLeft className="size-3.5 text-muted-foreground" />
              <span className="min-w-0 truncate leading-none">{tab.label}</span>
              {tab.needsInput ? (
                <span
                  className="inline-flex h-3.5 min-w-deck-badge shrink-0 items-center justify-center rounded-full bg-attn px-1 font-mono text-pill-group-badge leading-none font-semibold text-canvas"
                  data-slot="os-palette-tab-attention"
                >
                  1
                </span>
              ) : null}
              <span className="ml-auto shrink-0 text-eyebrow text-subtle">{tab.desktopName}</span>
            </CommandItem>
          ))}
          <EntityOverflow shown={entities.tabs.length} total={entities.tabTotal} />
        </CommandGroup>
      )}

      {destination || entities.worktrees.length === 0 ? null : (
        <CommandGroup
          className={GROUP_CLASS}
          data-testid="os-palette-section-worktrees"
          heading={m.shell_worktrees({}, { locale })}
        >
          {entities.worktrees.map(entry => (
            <CommandItem
              className={paletteRowClass}
              data-palette-row={`worktree:${entry.key}`}
              data-testid={`os-palette-worktree-${entry.key}`}
              forceMount
              key={entry.key}
              value={`worktree:${entry.key}`}
              onSelect={() => onSelectWorktree(entry)}
            >
              <FolderGit2 className="size-3.5 text-muted-foreground" />
              <span className="min-w-0 truncate leading-none">{entry.name}</span>
              {entry.worktree ? <ProfileOwnerTag owner={ownerFromRow(entry.worktree)} /> : null}
              <MonoId className="ml-auto" preserveCase size="sm" value={entry.branch} />
              {entry.workspaceLabel ? (
                <span className="shrink-0 text-eyebrow text-faint">{entry.workspaceLabel}</span>
              ) : null}
            </CommandItem>
          ))}
          <EntityOverflow shown={entities.worktrees.length} total={entities.worktreeTotal} />
        </CommandGroup>
      )}
    </>
  );
}
