import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useEffect } from "react";

import {
  Button,
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";

import type { ComputerId } from "@/lib/computer-scope";
import { cn } from "@/lib/utils";
import type { FileReference } from "@/systems/files";
import {
  canPromptSession,
  getSessionDisplayTitle,
  useSessionCatalog,
  useSessionCreateActions,
  type SessionListFilters,
  type SessionPayload,
} from "@/systems/session";

import { OsPaletteRowMark } from "../../components/os-palette-row-mark";
import { OsPaletteSessionRow } from "../../components/os-palette-session-row";
import { OsPaletteSessionRowsSkeleton } from "../../components/os-palette-skeletons";
import {
  paletteGroupClass,
  paletteInputRailClass,
  paletteRowClass,
  paletteRowTwoLineClass,
} from "../../lib/palette-view-inset";

const RECENT_SESSIONS: SessionListFilters = {
  archive: "exclude",
  subagents: "exclude",
  sort: "recent",
  limit: 100,
};

export interface FilesChatSessionDialogProps {
  /** What waits for a session; null keeps the dialog closed. */
  reference: FileReference | null;
  computerId: ComputerId;
  onChoose: (session: SessionPayload) => void;
  onCreated: (reference: FileReference, session: SessionPayload, computerId: ComputerId) => void;
  onClose: () => void;
}

/** Add to chat without a session to go to: the recent sessions of the file's root, or a new one. */
export function FilesChatSessionDialog({ reference, ...props }: FilesChatSessionDialogProps) {
  const locale = useLocale();
  return (
    <CommandDialog
      className="sm:max-w-lg"
      title={m.shell_apps_add_to_a_session({}, { locale })}
      description={m.shell_apps_choose_the_session_that_gets_the_file({}, { locale })}
      open={reference !== null}
      onOpenChange={open => {
        if (!open) props.onClose();
      }}
    >
      {reference ? <FilesChatSessions reference={reference} {...props} /> : null}
    </CommandDialog>
  );
}

function useFilesChatCatalog(root: FileReference["root"], computerId: ComputerId) {
  const worktreeId = root.kind === "workspace" ? root.worktreeId : undefined;
  const catalog = useSessionCatalog(
    { kind: "project", workspaceId: root.workspaceId },
    worktreeId ? { ...RECENT_SESSIONS, worktree: worktreeId } : RECENT_SESSIONS,
    true,
    { computerId, facets: false }
  );
  // The daemon filters by a worktree, but not by "none": the checkout keeps its own sessions here.
  const sessions = catalog.sessions.filter(
    session => canPromptSession(session) && (worktreeId || !session.worktree_id)
  );
  const empty = sessions.length === 0;
  const { hasMore, paging, loadMore } = catalog;
  const failed = catalog.failed && empty;
  // A page can hold only sessions that this list leaves out, so an empty list reads on to the end.
  const readOn = empty && hasMore && !paging && !catalog.failed;
  useEffect(() => {
    if (readOn) loadMore();
  }, [readOn, loadMore]);
  const loading =
    catalog.loading || (empty && !failed && (catalog.placeholder || paging || hasMore));
  return { sessions, worktreeId, empty, failed, loading, retry: catalog.retry };
}

function FilesChatSessions({
  reference,
  computerId,
  onChoose,
  onCreated,
  onClose,
}: FilesChatSessionDialogProps & { reference: FileReference }) {
  const locale = useLocale();
  const { root } = reference;
  const { sessions, worktreeId, empty, failed, loading, retry } = useFilesChatCatalog(
    root,
    computerId
  );
  const { openForAgent, openForWorktree } = useSessionCreateActions();
  const startSession = () => {
    const created = (session: SessionPayload, sessionComputer: ComputerId) =>
      onCreated(reference, session, sessionComputer);
    onClose();
    if (worktreeId) {
      openForWorktree(root.workspaceId, worktreeId, computerId, created);
      return;
    }
    openForAgent("", {
      workspaceId: root.workspaceId,
      computerId,
      fixedComputer: true,
      onCreated: created,
    });
  };
  return (
    <Command className={cn("h-auto", paletteInputRailClass)} data-testid="files-chat-sessions">
      <CommandInput
        aria-label={m.shell_apps_search_sessions({}, { locale })}
        autoFocus
        placeholder={m.shell_apps_search_sessions({}, { locale })}
        variant="quiet"
      />
      <CommandList className="max-h-[min(24rem,50vh)] px-1 pb-1">
        {loading ? (
          <OsPaletteSessionRowsSkeleton
            count={3}
            label={m.shell_apps_loading_sessions({}, { locale })}
          />
        ) : failed ? (
          <div className="flex flex-wrap items-center gap-2 px-3 py-2" role="alert">
            <p className="min-w-0 grow text-small-body text-muted-foreground">
              {m.shell_apps_couldnt_load_sessions({}, { locale })}
            </p>
            <Button type="button" variant="outline" size="xs" onClick={() => retry()}>
              {m.shell_apps_try_again({}, { locale })}
            </Button>
          </div>
        ) : (
          <CommandEmpty>
            {empty
              ? m.shell_apps_no_sessions_here({}, { locale })
              : m.shell_apps_no_matching_sessions({}, { locale })}
          </CommandEmpty>
        )}
        {!empty ? (
          <CommandGroup
            className={paletteGroupClass}
            heading={m.shell_apps_recent_sessions({}, { locale })}
          >
            {sessions.map(session => (
              <CommandItem
                className={paletteRowTwoLineClass}
                data-testid={`files-chat-session-${session.id}`}
                key={session.id}
                keywords={[getSessionDisplayTitle(session, undefined, locale), session.agent_name]}
                onSelect={() => onChoose(session)}
                value={session.id}
              >
                <OsPaletteSessionRow session={session} />
              </CommandItem>
            ))}
          </CommandGroup>
        ) : null}
        {/* Always on offer, so a search that finds nothing still has a way out. */}
        <CommandGroup className={paletteGroupClass} forceMount>
          <CommandItem
            className={paletteRowClass}
            data-testid="files-chat-new-session"
            forceMount
            onSelect={startSession}
            value="new-session"
          >
            {/* The mark column of a session row, so the label stands on the session titles. */}
            <OsPaletteRowMark className="text-subtle">
              <Plus aria-hidden="true" />
            </OsPaletteRowMark>
            {m.shell_apps_new_session({}, { locale })}
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </Command>
  );
}
