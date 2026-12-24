/**
 * The conversation beside the results, drawn as the session draws it, at the selected match. The
 * keyboard focus stays in the field.
 */
import { ChevronDown, ChevronUp, FileText, SquareTerminal } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import { Button, Icon, Time } from "@compozy/ui";

import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

import { projectName } from "../session-list-filter-kit/fixtures";
import { ago } from "./corpus";
import { matchesOf } from "./engine";
import { sessionPlace } from "./rows";
import { SearchSegments } from "./segments";
import { Turn, WordMarks } from "./turns";
import type { CorpusMessage, CorpusSession, SearchMatch, TargetHit } from "./types";

const SHOWN = 5;

/** Five messages with the selected one in the middle. Without one, the last messages. */
function around(messages: readonly CorpusMessage[], sequence: number | null) {
  const at = messages.findIndex(message => message.sequence === sequence);
  if (at < 0) return messages.slice(-SHOWN);
  const from = Math.max(0, Math.min(at - 2, messages.length - SHOWN));
  return messages.slice(from, from + SHOWN);
}

function wordsOf(matches: readonly SearchMatch[]): string[] {
  const hits = matches.flatMap(match => match.segments.filter(segment => segment.hit));
  return [...new Set(hits.map(segment => segment.text))];
}

export interface SessionSearchPreviewProps {
  entry: CorpusSession;
  query: string;
  sequence: number | null;
  /** The file or command that matched, for `file:` and `cmd:`. */
  target?: TargetHit;
  /** The message was removed after the search. */
  gone?: boolean;
  onStep: (delta: 1 | -1) => void;
}

function MatchStepper({
  matches,
  sequence,
  onStep,
}: {
  matches: readonly SearchMatch[];
  sequence: number | null;
  onStep: (delta: 1 | -1) => void;
}) {
  const at = matches.findIndex(match => match.sequence === sequence);
  if (matches.length < 2 || at < 0) return null;
  return (
    <div aria-label="Matches" className="flex shrink-0 items-center gap-1" role="group">
      <span className="me-1 text-small-body text-fg-2 tabular-nums" role="status">
        {at + 1} of {matches.length}
      </span>
      <Button
        aria-label="Previous match"
        onClick={() => onStep(-1)}
        size="icon-sm"
        tabIndex={-1}
        type="button"
        variant="quiet"
      >
        <Icon as={ChevronUp} size="sm" />
      </Button>
      <Button
        aria-label="Next match"
        onClick={() => onStep(1)}
        size="icon-sm"
        tabIndex={-1}
        type="button"
        variant="quiet"
      >
        <Icon as={ChevronDown} size="sm" />
      </Button>
    </div>
  );
}

function TargetCard({ hit }: { hit: TargetHit }) {
  const { target } = hit;
  return (
    <div className="flex items-start gap-3 rounded-lg border border-line px-4 py-3">
      <Icon
        as={target.kind === "file" ? FileText : SquareTerminal}
        className="mt-0.5 text-subtle"
        size="sm"
      />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="font-mono text-small-body leading-5 break-all text-fg">
          <SearchSegments segments={hit.segments} />
        </span>
        <span className="text-small-body text-subtle">
          {target.action} {target.uses === 1 ? "once" : `${target.uses} times`}, last{" "}
          <Time iso={hit.at} mode="compact" /> ago
        </span>
      </div>
    </div>
  );
}

export function SessionSearchPreview({
  entry,
  query,
  sequence,
  target,
  gone = false,
  onStep,
}: SessionSearchPreviewProps) {
  const root = useRef<HTMLDivElement>(null);
  const matches = matchesOf(entry, query);
  const { session } = entry;
  const place = sessionPlace(session);
  const shown = entry.messages.find(message => message.sequence === sequence);
  const active = sequence === null ? null : String(sequence);
  useEffect(() => {
    const box = root.current;
    if (!box) return;
    const row = active && box.querySelector<HTMLElement>(`[data-message-id="${active}"]`);
    // The match sits a third down, with the message before it still in view.
    box.scrollTop = row ? row.offsetTop - box.clientHeight / 3 : box.scrollHeight;
  }, [session.id, active]);

  return (
    <section
      aria-label={`Preview of ${session.name}`}
      className="flex h-full min-h-0 flex-col"
      data-testid="session-search-preview"
    >
      <header className="flex items-center gap-6 px-8 pt-6 pb-5">
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <h3 className="truncate text-prose-h2 font-semibold text-fg-strong">{session.name}</h3>
          <p className="flex min-w-0 items-center gap-2 text-small-body text-subtle">
            <AgentIdentityChip name={session.agent_name ?? ""} />
            <span aria-hidden="true">·</span>
            <span className="truncate">{projectName(session.workspace_id)}</span>
            {place ? (
              <>
                <span aria-hidden="true">·</span>
                <span>{place}</span>
              </>
            ) : null}
            <span aria-hidden="true">·</span>
            <Time
              className="shrink-0"
              iso={shown ? ago(shown.minutes) : session.updated_at}
              mode="compact"
            />
          </p>
        </div>
        {gone ? null : <MatchStepper matches={matches} onStep={onStep} sequence={sequence} />}
      </header>
      {gone ? (
        <p
          className="grid min-h-0 flex-1 place-items-center px-8 pb-16 text-body text-subtle"
          role="status"
        >
          This message is no longer in the session.
        </p>
      ) : (
        <div className="relative min-h-0 flex-1 overflow-y-auto overscroll-contain px-8" ref={root}>
          {wordsOf(matches).map(word => (
            <WordMarks active={active} key={word} root={root} word={word} />
          ))}
          <div className="mx-auto flex max-w-3xl flex-col gap-7 pt-1 pb-10">
            {target ? <TargetCard hit={target} /> : null}
            {around(entry.messages, sequence).map(message => (
              <div data-message-id={message.sequence} key={message.sequence}>
                <Turn message={message} />
              </div>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
