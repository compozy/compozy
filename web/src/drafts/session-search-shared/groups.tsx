/** The result groups of the palette: one row shape, one heading, no rules between groups. */
import type { ReactNode } from "react";

import { CommandGroup, CommandItem, cn } from "@compozy/ui";

import {
  SessionMessageResult,
  SessionTargetResult,
  SessionTitleResult,
  type ResultRowSize,
} from "./result-row";
import { lineRowClass, resultRowClass, rowValue } from "./rows";
import type { SearchAnswer } from "./types";

export function PaletteGroup({ heading, children }: { heading: string; children: ReactNode }) {
  return (
    <CommandGroup
      className={cn(
        "p-0 not-first:mt-4",
        "**:[[cmdk-group-heading]]:px-3 **:[[cmdk-group-heading]]:pt-1 **:[[cmdk-group-heading]]:pb-2",
        "**:[[cmdk-group-heading]]:font-medium **:[[cmdk-group-heading]]:text-subtle"
      )}
      heading={heading}
    >
      {children}
    </CommandGroup>
  );
}

/** A row that acts on the search itself, such as a wider scope. */
export function PaletteActionRow({
  value,
  icon,
  end,
  onSelect,
  children,
}: {
  value: string;
  icon: ReactNode;
  end?: ReactNode;
  onSelect: () => void;
  children: ReactNode;
}) {
  return (
    <CommandItem className={lineRowClass} forceMount onSelect={onSelect} value={value}>
      <span className="grid size-5 shrink-0 place-items-center text-subtle">{icon}</span>
      <span className="min-w-0 truncate leading-5">{children}</span>
      {end ? <span className="ms-auto shrink-0 text-eyebrow text-subtle">{end}</span> : null}
    </CommandItem>
  );
}

export function SessionResultGroups({
  answer,
  project,
  size = "view",
  sessionLimit = 50,
  messageLimit = 50,
  onOpen,
  pending,
}: {
  answer: SearchAnswer;
  project: boolean;
  size?: ResultRowSize;
  sessionLimit?: number;
  messageLimit?: number;
  onOpen: (sessionId: string, sequence?: number) => void;
  /** Rows in place of "In messages" while the first answer is on its way. */
  pending?: ReactNode;
}) {
  const sessions = answer.sessions.slice(0, sessionLimit);
  const messages = answer.messages.slice(0, messageLimit);
  return (
    <>
      {sessions.length > 0 ? (
        <PaletteGroup heading="Sessions">
          {sessions.map(hit => (
            <CommandItem
              className={resultRowClass}
              forceMount
              key={hit.session.id}
              onSelect={() => onOpen(hit.session.id)}
              value={rowValue.session(hit.session.id)}
            >
              <SessionTitleResult hit={hit} project={project} size={size} />
            </CommandItem>
          ))}
        </PaletteGroup>
      ) : null}
      {pending || messages.length > 0 ? (
        <PaletteGroup heading="In messages">
          {pending ??
            messages.map(hit => (
              <CommandItem
                className={resultRowClass}
                forceMount
                key={hit.session.id}
                onSelect={() => onOpen(hit.session.id, hit.match.sequence)}
                value={rowValue.message(hit.session.id)}
              >
                <SessionMessageResult hit={hit} project={project} size={size} />
              </CommandItem>
            ))}
        </PaletteGroup>
      ) : null}
      {answer.targets.length > 0 ? (
        <PaletteGroup heading="Files and commands">
          {answer.targets.map(hit => (
            <CommandItem
              className={resultRowClass}
              forceMount
              key={hit.session.id}
              onSelect={() => onOpen(hit.session.id, hit.target.sequence)}
              value={rowValue.target(hit.session.id)}
            >
              <SessionTargetResult hit={hit} project={project} />
            </CommandItem>
          ))}
        </PaletteGroup>
      ) : null}
    </>
  );
}
