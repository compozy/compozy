import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";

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
  getSessionDisplayTitle,
  useSessionCreateActions,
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
import { useFilesChatCatalog } from "./hooks/use-files-chat-catalog";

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
