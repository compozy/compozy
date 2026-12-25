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
import { paletteRootGroupClass, paletteRowClass } from "../lib/palette-view-inset";
import { OsPaletteEntityOverflow } from "./os-palette-entity-overflow";
import { OsPaletteRowMark } from "./os-palette-row-mark";
import {
  OsPaletteMessagesGroup,
  OsPaletteSessionsGroup,
  OsPaletteShowAllResultsRow,
} from "./os-palette-sessions-group";

export interface OsPaletteEntitySectionsProps {
  entities: OsPaletteEntities;
  /** Destination mode offers sessions as tab targets and hides the rest. */
  destination: boolean;
  onOpenSession: (session: OsPaletteEntities["sessions"][number]) => void;
  /** Opens the Sessions view with every result of the search. */
  onShowAllResults?: () => void;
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
  const groupClass = paletteRootGroupClass(entities.sessionSearch !== undefined);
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
      className={groupClass}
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
          <OsPaletteRowMark>
            <Icon aria-hidden="true" className="size-3.5" />
          </OsPaletteRowMark>
          <span className="min-w-0 truncate">{label}</span>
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
  onShowAllResults,
  onGoToTab,
  onSelectWorktree,
  onLinkSession,
  onMoveSession,
  onNewSessionSameSetup,
  onMoveToComputer,
  onRewindSession,
}: OsPaletteEntitySectionsProps) {
  const locale = useLocale();
  const search = entities.sessionSearch;
  const groupClass = paletteRootGroupClass(search !== undefined);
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
      <OsPaletteSessionsGroup
        onOpenSession={onOpenSession}
        searching={search !== undefined}
        sessions={entities.sessions}
        total={destination ? entities.sessionTotal : undefined}
      />
      {destination ? null : (
        <OsPaletteMessagesGroup
          messages={entities.messages}
          onOpenSession={onOpenSession}
          pending={search?.pending === true}
        />
      )}
      {destination || search === undefined || search.total === 0 || !onShowAllResults ? null : (
        <div className="mt-3">
          <OsPaletteShowAllResultsRow onSelect={onShowAllResults} search={search} />
        </div>
      )}

      {destination || entities.tabs.length === 0 ? null : (
        <CommandGroup
          className={groupClass}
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
              <OsPaletteRowMark>
                <ArrowRightLeft aria-hidden="true" className="size-3.5" />
              </OsPaletteRowMark>
              <span className="min-w-0 truncate">{tab.label}</span>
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
          <OsPaletteEntityOverflow shown={entities.tabs.length} total={entities.tabTotal} />
        </CommandGroup>
      )}

      {destination || entities.worktrees.length === 0 ? null : (
        <CommandGroup
          className={groupClass}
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
              <OsPaletteRowMark>
                <FolderGit2 aria-hidden="true" className="size-3.5" />
              </OsPaletteRowMark>
              <span className="min-w-0 truncate">{entry.name}</span>
              {entry.worktree ? <ProfileOwnerTag owner={ownerFromRow(entry.worktree)} /> : null}
              <MonoId className="ml-auto" preserveCase size="sm" value={entry.branch} />
              {entry.workspaceLabel ? (
                <span className="shrink-0 text-eyebrow text-faint">{entry.workspaceLabel}</span>
              ) : null}
            </CommandItem>
          ))}
          <OsPaletteEntityOverflow
            shown={entities.worktrees.length}
            total={entities.worktreeTotal}
          />
        </CommandGroup>
      )}
    </>
  );
}
