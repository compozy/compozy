/** The palette root while the field has text: titles, messages, then the ways to go further. */
import { Archive, FileText, Globe, MessagesSquare } from "@compozy/ui/icons";
import { useState } from "react";

import { Command, CommandDialog, CommandInput, CommandList } from "@compozy/ui";

import { OsPaletteFooter } from "@/systems/os/components/os-palette-footer";

import { goToDraft } from "../swarm-shared/go-to-state";
import { ago } from "./corpus";
import { goToMessage } from "./go-to-message";
import { PaletteActionRow, SessionResultGroups } from "./groups";
import { useRootPalette } from "./hooks/use-root-palette";
import { MessageResultSkeleton, SessionSearchNote } from "./notes";
import type { IndexState } from "./types";

const ROOT_SESSIONS = 3;
const VIEW_SLUG = "session-search-02-sessions-view";
const icon = "size-4";

export interface RootPaletteProps {
  query: string;
  /** The project in scope. Absent means All projects. */
  project?: string;
  index?: IndexState;
  oldComputer?: string;
  /** The first answer is on its way. */
  loading?: boolean;
}

export function RootPalette({
  query: initialQuery,
  project: initialProject,
  index = "ready",
  oldComputer,
  loading = false,
}: RootPaletteProps) {
  const [open, setOpen] = useState(true);
  const {
    active,
    answer,
    change,
    file,
    messageLimit,
    project,
    query,
    searchAll,
    selected,
    setSelected,
    total,
    waiting,
  } = useRootPalette({ query: initialQuery, project: initialProject, index, loading });
  return (
    <CommandDialog
      className="top-[9dvh] shell-wide:top-[12dvh] sm:max-w-(--width-modal-md)"
      onOpenChange={setOpen}
      open={open}
      title="Command palette"
    >
      <Command
        className="max-h-[82dvh] p-0"
        onValueChange={setSelected}
        shouldFilter={false}
        value={selected}
      >
        <div className="flex h-16 shrink-0 items-center border-b border-line px-3 [&>*]:flex-1 [&_[data-slot=command-input-group]]:h-12 [&_[data-slot=command-input-group]]:gap-3 [&_[data-slot=command-input-group]]:text-prose-h2">
          <CommandInput
            autoFocus
            onValueChange={change}
            placeholder="Search apps, sessions, messages, and actions…"
            value={query}
            variant="quiet"
          />
        </div>
        <CommandList className="max-h-none min-h-0 flex-1 scroll-py-3 px-2 py-3">
          <SessionResultGroups
            answer={answer}
            messageLimit={messageLimit}
            onOpen={(id, sequence) => goToMessage(id, query, sequence)}
            pending={waiting ? <MessageResultSkeleton /> : undefined}
            project={project === undefined}
            sessionLimit={ROOT_SESSIONS}
            size="root"
          />
          {active && !waiting ? (
            <RootFurther
              file={file}
              onSearchAll={project ? searchAll : undefined}
              query={query}
              total={total}
            />
          ) : null}
          {active ? null : <RootActions />}
        </CommandList>
        {active ? (
          <SessionSearchNote
            className="shrink-0 border-t border-line px-5 py-3"
            index={index}
            oldComputer={oldComputer}
          />
        ) : null}
        <OsPaletteFooter className="shrink-0 border-line px-5 py-3" enterHint="open" />
      </Command>
    </CommandDialog>
  );
}

/** After the results: the text that matched nothing, then the ways to go further. */
function RootFurther({
  file,
  onSearchAll,
  query,
  total,
}: {
  file: string | null;
  /** Absent under All projects. */
  onSearchAll?: () => void;
  query: string;
  total: number;
}) {
  return (
    <>
      {total === 0 ? (
        <p className="px-3 pt-2 pb-3 text-item-title text-subtle" role="status">
          No sessions match “{query.trim()}”
        </p>
      ) : null}
      <div className={total > 0 ? "mt-3" : undefined}>
        {total > 0 ? <ShowAllRow total={total} /> : null}
        {file ? (
          <PaletteActionRow
            end={<span className="font-mono text-mono-id">file:{file}</span>}
            icon={<FileText className={icon} />}
            onSelect={() => goToDraft(VIEW_SLUG, "file")}
            value="used-file"
          >
            Sessions that used {file}
          </PaletteActionRow>
        ) : null}
        {onSearchAll ? (
          <PaletteActionRow
            icon={<Globe className={icon} />}
            onSelect={onSearchAll}
            value="all-projects"
          >
            Search all projects
          </PaletteActionRow>
        ) : null}
      </div>
    </>
  );
}

function ShowAllRow({ total }: { total: number }) {
  return (
    <PaletteActionRow
      end={`${total} ${total === 1 ? "session" : "sessions"}`}
      icon={<MessagesSquare className={icon} />}
      onSelect={() => goToDraft(VIEW_SLUG, "results")}
      value="show-all"
    >
      Show all results in Sessions
    </PaletteActionRow>
  );
}

/** Below two characters the palette is the one of today. The draft shows only its session rows. */
function RootActions() {
  return (
    <>
      <PaletteActionRow
        icon={<MessagesSquare className={icon} />}
        onSelect={() => goToDraft(VIEW_SLUG, "empty")}
        value="sessions"
      >
        Sessions
      </PaletteActionRow>
      <PaletteActionRow
        icon={<Archive className={icon} />}
        onSelect={() => undefined}
        value={`archived:${ago(0).slice(0, 4)}`}
      >
        Archived sessions
      </PaletteActionRow>
    </>
  );
}
