/** S9's list of changes: who changed the notes, when, which lines, and Undo for one of them. */
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertAction,
  AlertTitle,
  Button,
  Skeleton,
  SkeletonRegion,
  Spinner,
  Time,
  Timeline,
  TimelineEvent,
} from "@compozy/ui";
import { useRef, useState } from "react";

import type { MemoryChangesModel } from "../../hooks/use-memory-changes";
import {
  memoryChangeAuthor,
  memoryChangeHint,
  memoryChangeLines,
  memoryChangeTitle,
  memoryLineLabel,
  memoryUndoRefusal,
  type MemoryChangeLine,
} from "../../lib/agent-memory-changes";
import type { AgentMemoryChange } from "../../types";
import { InlineCodeText } from "../inline-code-text";
import { EditorCard } from "./rich-controls";

const PAGE = 8;

function ChangeLines({ lines }: { lines: readonly MemoryChangeLine[] }) {
  const locale = useLocale();
  if (lines.length === 0) return null;
  return (
    <ul className="flex min-w-0 flex-col gap-1.5">
      {lines.map(line => (
        <li className="flex min-w-0 flex-col" key={line.id}>
          <span className="text-eyebrow text-muted-foreground">
            {memoryLineLabel(line.fate, locale)}
          </span>
          <span className="text-small-body wrap-anywhere text-fg-2">
            <InlineCodeText text={line.text} />
          </span>
        </li>
      ))}
    </ul>
  );
}

function ChangeRow({
  change,
  agentLabel,
  disabled,
  undoing,
  onUndo,
}: {
  change: AgentMemoryChange;
  agentLabel: string;
  disabled: boolean;
  undoing: boolean;
  onUndo: () => void;
}) {
  const locale = useLocale();
  const title = memoryChangeTitle(change.kind, locale);
  const lines = memoryChangeLines(change);
  const hint = memoryChangeHint(change, lines.length, locale);
  const refusal = memoryUndoRefusal(change, locale);
  return (
    <TimelineEvent
      data-testid="agent-memory-change"
      description={
        <>
          {memoryChangeAuthor(change.author, agentLabel, locale)}
          {" · "}
          <Time iso={new Date(change.created_at).toISOString()} />
        </>
      }
      title={title}
    >
      <ChangeLines lines={lines} />
      {hint ? <p className="text-small-body text-muted-foreground">{hint}</p> : null}
      {change.can_undo ? (
        <Button
          aria-label={m.agent_editors_memory_undo_name({ change: title }, { locale })}
          className="-ml-2 self-start"
          disabled={disabled}
          onClick={onUndo}
          size="xs"
          type="button"
          variant="ghost"
        >
          {undoing ? <Spinner aria-hidden="true" /> : null}
          {m.agent_editors_memory_undo({}, { locale })}
        </Button>
      ) : null}
      {refusal ? <p className="text-small-body text-muted-foreground">{refusal}</p> : null}
    </TimelineEvent>
  );
}

function ChangesLoading() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex flex-col gap-2"
      label={m.agent_editors_memory_changes_loading({}, { locale })}
    >
      <Skeleton className="h-3.5 w-3/5" />
      <Skeleton className="h-3 w-full" />
      <Skeleton className="h-3 w-2/5" />
    </SkeletonRegion>
  );
}

function ChangesFailed({ onRetry }: { onRetry: () => void }) {
  const locale = useLocale();
  return (
    <Alert variant="destructive">
      <AlertTitle>{m.agent_editors_memory_changes_failed({}, { locale })}</AlertTitle>
      <AlertAction>
        <Button onClick={onRetry} size="xs" type="button" variant="secondary">
          {m.agent_editors_try_again({}, { locale })}
        </Button>
      </AlertAction>
    </Alert>
  );
}

interface ChangesCardProps {
  agentLabel: string;
  changes: MemoryChangesModel;
  /** Unsaved edits on screen: an undo replaces the file under them. */
  dirty: boolean;
  /** Another write of this memory is in progress. */
  busy: boolean;
}

function ChangeList({
  agentLabel,
  changes,
  dirty,
  busy,
  onUndoStart,
}: ChangesCardProps & { onUndoStart: () => void }) {
  const locale = useLocale();
  const [shown, setShown] = useState(PAGE);
  const { items, undoing } = changes;
  return (
    <>
      {dirty ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_editors_memory_changes_dirty({}, { locale })}
        </p>
      ) : null}
      <Timeline ariaLabel={m.agent_editors_memory_changes_list({}, { locale })}>
        {items.slice(0, shown).map(change => (
          <ChangeRow
            agentLabel={agentLabel}
            change={change}
            disabled={dirty || busy || undoing !== null}
            key={change.id}
            onUndo={() => {
              onUndoStart();
              changes.undo(change.id);
            }}
            undoing={undoing === change.id}
          />
        ))}
      </Timeline>
      {items.length > shown ? (
        <Button
          className="self-start"
          onClick={() => setShown(count => count + PAGE)}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.agent_editors_memory_changes_more({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}

export function ChangesCard(props: ChangesCardProps) {
  const locale = useLocale();
  const heading = useRef<HTMLHeadingElement>(null);
  const { items, loading, failed, retry } = props.changes;
  // The button is disabled during the undo and can leave after it, so the focus moves first. The
  // result of the undo arrives before the row changes, which is too early to find a lost focus.
  const keepFocus = () => heading.current?.focus({ preventScroll: true });
  return (
    <EditorCard className="gap-4">
      <h2 className="text-item-title font-medium text-fg outline-none" ref={heading} tabIndex={-1}>
        {m.agent_editors_memory_changes({}, { locale })}
      </h2>
      {failed ? <ChangesFailed onRetry={retry} /> : null}
      {loading ? <ChangesLoading /> : null}
      {items.length > 0 ? <ChangeList {...props} onUndoStart={keepFocus} /> : null}
      {!loading && !failed && items.length === 0 ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_editors_memory_changes_empty({}, { locale })}
        </p>
      ) : null}
    </EditorCard>
  );
}
