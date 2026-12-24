import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Icon, Skeleton, SkeletonRegion, Time } from "@compozy/ui";
import { ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { Fragment, useRef, type MouseEvent, type ReactNode } from "react";

import { useSessionFindHighlights } from "@/components/assistant-ui/hooks/use-session-find-highlights";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

import type { SessionSearchPreviewModel } from "../../hooks/use-session-search-preview";
import {
  useOutOfTabOrder,
  useSessionSearchPreviewScroll,
} from "../../hooks/use-session-search-preview-scroll";
import {
  sessionSearchShelfLabel,
  type SessionSearchResultView,
} from "../../lib/session-search-row";
import { SessionSearchPreviewMessage } from "./session-search-preview-message";
import { SessionSearchUsedCard } from "./session-search-used";

export type SessionSearchPreviewState = Omit<SessionSearchPreviewModel, "value">;

export interface SessionSearchPreviewProps {
  /** The result that the conversation belongs to. */
  result: SessionSearchResultView;
  /** The project or the computer of the session. */
  place?: string;
  preview: SessionSearchPreviewState;
}

/** The session that holds the message: the child when the match is in one. */
function conversationOf({ said, title, used, agentName, matchedChild }: SessionSearchResultView) {
  const child =
    used?.child ??
    matchedChild ??
    (said?.childTitle ? { title: said.childTitle, agentName: said.agentName } : undefined);
  return {
    title: child?.title ?? title.map(segment => segment.text).join(""),
    agentName: child?.agentName || agentName,
  };
}

/** The field keeps the focus, so the arrows go on with the results. */
function keepFocus(event: MouseEvent) {
  event.preventDefault();
}

function MatchStepper({ preview }: { preview: SessionSearchPreviewState }) {
  const locale = useLocale();
  const { matchCount, next, position, previous } = preview;
  if (next === undefined || previous === undefined) return null;
  const count = matchCount.toLocaleString(locale);
  return (
    <div
      aria-label={m.session_list_search_match_group({}, { locale })}
      className="flex shrink-0 items-center gap-1"
      role="group"
    >
      <span className="me-1 text-small-body text-fg-2 tabular-nums" role="status">
        {position !== null
          ? m.session_list_search_match_position({ position, count }, { locale })
          : m.session_list_search_matches({ count }, { locale })}
      </span>
      <Button
        aria-label={m.session_list_search_previous_match({}, { locale })}
        onClick={previous}
        onMouseDown={keepFocus}
        size="icon-sm"
        tabIndex={-1}
        type="button"
        variant="quiet"
      >
        <Icon as={ChevronUp} size="sm" />
      </Button>
      <Button
        aria-label={m.session_list_search_next_match({}, { locale })}
        onClick={next}
        onMouseDown={keepFocus}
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

function PreviewHeader({ result, place, preview }: SessionSearchPreviewProps) {
  const locale = useLocale();
  const { title, agentName } = conversationOf(result);
  const at = preview.messages.find(message => message.selected)?.at ?? result.at;
  const facts: { id: string; node: ReactNode }[] = [
    { id: "agent", node: agentName ? <AgentIdentityChip name={agentName} /> : null },
    { id: "place", node: place ? <span className="truncate">{place}</span> : null },
    { id: "shelf", node: sessionSearchShelfLabel(result.shelf, locale) },
    { id: "time", node: at ? <Time className="shrink-0" iso={at} mode="compact" /> : null },
  ].filter(fact => Boolean(fact.node));
  return (
    <header className="flex shrink-0 items-center gap-6 px-8 pt-6 pb-5">
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <h3 className="truncate text-prose-h2 font-semibold text-fg-strong">{title}</h3>
        <div className="flex min-w-0 items-center gap-2 text-small-body text-subtle">
          {facts.map((fact, index) => (
            <Fragment key={fact.id}>
              {index > 0 ? <span aria-hidden="true">·</span> : null}
              {fact.node}
            </Fragment>
          ))}
        </div>
      </div>
      {preview.status === "gone" ? null : <MatchStepper preview={preview} />}
    </header>
  );
}

function PreviewNote({ children }: { children: ReactNode }) {
  return (
    <p
      className="grid min-h-0 flex-1 place-items-center px-8 pb-16 text-center text-body text-subtle"
      role="status"
    >
      {children}
    </p>
  );
}

function PreviewSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="mx-auto flex w-full max-w-3xl flex-col gap-7 px-8 pt-1"
      label={m.session_list_search_preview_loading({}, { locale })}
    >
      <Skeleton className="ms-auto h-10 w-1/2 rounded-xl" />
      <div className="flex flex-col gap-2.5">
        {["w-11/12", "w-4/5", "w-3/5"].map(width => (
          <Skeleton className={cn("h-3", width)} key={width} />
        ))}
      </div>
    </SkeletonRegion>
  );
}

function PreviewMessages({
  preview: { messages, needles, sequence },
}: {
  preview: SessionSearchPreviewState;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const active = sequence === null ? null : String(sequence);
  useSessionFindHighlights(boxRef, needles, active);
  useSessionSearchPreviewScroll(boxRef, messages, active);
  useOutOfTabOrder(boxRef);
  return (
    <div
      className="relative min-h-0 flex-1 overflow-y-auto overscroll-contain px-8"
      ref={boxRef}
      tabIndex={-1}
    >
      <div className="mx-auto flex max-w-3xl flex-col gap-7 pt-1 pb-10">
        {messages.map(message => (
          <div data-message-id={message.sequence} key={message.sequence}>
            <SessionSearchPreviewMessage message={message} />
          </div>
        ))}
      </div>
    </div>
  );
}

function PreviewBody({ preview }: { preview: SessionSearchPreviewState }) {
  const locale = useLocale();
  if (preview.status === "loading") return <PreviewSkeleton />;
  if (preview.status === "gone") {
    return <PreviewNote>{m.session_list_search_preview_gone({}, { locale })}</PreviewNote>;
  }
  if (preview.status === "unavailable") {
    return <PreviewNote>{m.session_list_search_preview_unavailable({}, { locale })}</PreviewNote>;
  }
  return preview.messages.length === 0 ? (
    <PreviewNote>{m.session_list_search_preview_empty({}, { locale })}</PreviewNote>
  ) : (
    <PreviewMessages preview={preview} />
  );
}

/**
 * The conversation of a result, drawn as the session draws it, at the match that is selected. The
 * keyboard stays in the field of the surface around it.
 */
export function SessionSearchPreview({ result, place, preview }: SessionSearchPreviewProps) {
  const locale = useLocale();
  const { title } = conversationOf(result);
  return (
    <section
      aria-label={m.session_list_search_preview_of({ title }, { locale })}
      className="flex h-full min-h-0 flex-col"
      data-testid="session-search-preview"
    >
      <PreviewHeader place={place} preview={preview} result={result} />
      {result.used ? (
        <div className="mx-8 shrink-0 pt-1 pb-6">
          <div className="mx-auto max-w-3xl">
            <SessionSearchUsedCard at={result.at} used={result.used} />
          </div>
        </div>
      ) : null}
      <PreviewBody preview={preview} />
    </section>
  );
}
