import {
  ArrowRightLeft,
  CornerDownRight,
  FolderGit2,
  Link2,
  MessageSquarePlus,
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
  if (total <= shown) return null;
  return <div className="px-3 py-1 text-eyebrow text-faint">{`showing ${shown} of ${total}`}</div>;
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
}: OsPaletteEntitySectionsProps) {
  const { linkSessionId, moveSessionId, sameSetupSessionId } = entities;
  const showLink = Boolean(linkSessionId && onLinkSession);
  const showMove = Boolean(moveSessionId && onMoveSession);
  const showSameSetup = Boolean(sameSetupSessionId && onNewSessionSameSetup);
  return (
    <>
      {showLink || showMove || showSameSetup ? (
        <CommandGroup
          className={GROUP_CLASS}
          data-testid="os-palette-section-session-link"
          heading="This session"
        >
          {linkSessionId && onLinkSession ? (
            <CommandItem
              className={paletteRowClass}
              data-palette-row="session-link"
              data-testid="os-palette-session-link"
              forceMount
              value="session-link"
              onSelect={() => onLinkSession(linkSessionId)}
            >
              <Link2 aria-hidden="true" className="size-3.5 text-muted-foreground" />
              Link a pull request or branch…
            </CommandItem>
          ) : null}
          {moveSessionId && onMoveSession ? (
            <CommandItem
              className={paletteRowClass}
              data-palette-row="session-move-under"
              data-testid="os-palette-session-move-under"
              forceMount
              value="session-move-under"
              onSelect={() => onMoveSession(moveSessionId)}
            >
              <CornerDownRight aria-hidden="true" className="size-3.5 text-muted-foreground" />
              Move under another session…
            </CommandItem>
          ) : null}
          {sameSetupSessionId && onNewSessionSameSetup ? (
            <CommandItem
              className={paletteRowClass}
              data-palette-row="session-same-setup"
              data-testid="os-palette-session-same-setup"
              forceMount
              value="session-same-setup"
              onSelect={() => onNewSessionSameSetup(sameSetupSessionId)}
            >
              <MessageSquarePlus aria-hidden="true" className="size-3.5 text-muted-foreground" />
              New session with same setup
            </CommandItem>
          ) : null}
        </CommandGroup>
      ) : null}
      {entities.sessions.length > 0 ? (
        <CommandGroup
          className={GROUP_CLASS}
          data-testid="os-palette-section-sessions"
          heading="Sessions"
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
          heading="Go to tab"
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
          heading="Worktrees"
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
