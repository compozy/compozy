import { ChevronDown, ChevronUp, MessageCircleQuestion } from "@compozy/ui/icons";
import { useId, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";

import {
  Button,
  ChoiceFree,
  ChoiceFreeBar,
  ChoiceFreeTextarea,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Dock,
  KindIcon,
} from "@compozy/ui";

import { useClarificationDock } from "../hooks/use-clarification-dock";
import { formatClarifyDeadline } from "../lib/clarify-event";
import type { ClarificationPending } from "../types";

export interface ClarificationDockProps {
  enabled?: boolean;
  clarification: ClarificationPending;
  sessionId: string;
  workspaceId: string;
  /** "1/N" when more decisions wait behind this one. */
  countLabel: string | null;
  onResolved: () => void;
}

function indexedChoices(choices: readonly string[]) {
  const occurrences = new Map<string, number>();
  return choices.map((choice, index) => {
    const occurrence = (occurrences.get(choice) ?? 0) + 1;
    occurrences.set(choice, occurrence);
    return { choice, index, key: `${choice}\u0000${occurrence}` };
  });
}

/** First non-blank line — the collapsed dock's one-line summary of the question. */
function questionSummary(question: string): string {
  return question.split("\n").find(line => line.trim().length > 0) ?? question;
}

type ClarificationDockState = ReturnType<typeof useClarificationDock>;

/** The dock's question title: the full multiline question, or its first line while collapsed. */
function ClarificationQuestionTitle({
  expanded,
  question,
  describedBy,
}: {
  expanded: boolean;
  question: string;
  describedBy: string | undefined;
}) {
  if (!expanded) {
    return (
      <Dock.Title
        data-testid="clarification-dock-question"
        aria-describedby={describedBy}
        className="col-start-2 row-start-1 min-w-0 truncate py-1"
      >
        {questionSummary(question)}
      </Dock.Title>
    );
  }
  return (
    <Dock.Title
      multiline
      data-testid="clarification-dock-question"
      aria-describedby={describedBy}
      tabIndex={0}
      className="col-start-2 row-start-1 min-h-0 self-stretch overflow-y-auto rounded-xs py-1 wrap-anywhere focus-visible:shadow-focus-inset focus-visible:outline-none"
    >
      {question}
    </Dock.Title>
  );
}

/** The free-text form shared by the free-only question and the revealed choice row. */
function ClarificationFreeText({ dock }: { dock: ClarificationDockState }) {
  const handleKeyDown = (event: ReactKeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
    event.preventDefault();
    dock.submitText();
  };

  return (
    <ChoiceFree id="clarification-dock-free" data-testid="clarification-dock-free">
      <ChoiceFreeTextarea
        autoFocus={dock.hasChoices}
        aria-label="Your answer"
        data-testid="clarification-dock-text-input"
        disabled={dock.isSubmitting}
        onChange={event => dock.setText(event.target.value)}
        onKeyDown={handleKeyDown}
        placeholder="Type your answer…"
        rows={2}
        value={dock.text}
      />
      <ChoiceFreeBar>
        <span className="flex-1" />
        <Button
          variant="primary"
          data-testid="clarification-dock-submit"
          disabled={!dock.canSubmitText}
          onClick={dock.submitText}
          kbd="↵"
        >
          Send answer
        </Button>
      </ChoiceFreeBar>
    </ChoiceFree>
  );
}

/** Informational note for provider options the choice cap dropped. */
function ClarificationTruncatedNotice({ count, id }: { count: number; id: string }) {
  if (count <= 0) return null;
  return (
    <p
      id={id}
      data-testid="clarification-dock-truncated"
      className="mt-2 px-2 text-small-body text-muted-foreground"
    >
      {count === 1 ? "1 more option wasn’t shown." : `${count} more options weren’t shown.`}
    </p>
  );
}

/** Choices with the trailing "Something else…" row, or the plain free-text form. */
function ClarificationAnswers({
  dock,
  freeTextOpen,
  onToggleFreeText,
  truncatedChoices,
  truncatedNoticeId,
}: {
  dock: ClarificationDockState;
  freeTextOpen: boolean;
  onToggleFreeText: () => void;
  truncatedChoices: number;
  truncatedNoticeId: string;
}) {
  if (!dock.hasChoices) return <ClarificationFreeText dock={dock} />;

  if (dock.multiple) {
    const selected = new Set(dock.selectedIndices);
    return (
      <>
        <ChoiceList aria-label="Answer choices" data-testid="clarification-dock-choices">
          {indexedChoices(dock.choices).map(({ choice, index, key }) => (
            <ChoiceRow
              key={key}
              data-testid="clarification-dock-choice"
              data-choice-index={index}
              aria-pressed={selected.has(index)}
              disabled={dock.isSubmitting}
              onClick={() => dock.toggleChoice(index)}
            >
              {index < dock.choiceKeyLimit ? <ChoiceKey>{index + 1}</ChoiceKey> : null}
              {choice}
            </ChoiceRow>
          ))}
        </ChoiceList>
        <ClarificationTruncatedNotice count={truncatedChoices} id={truncatedNoticeId} />
        {dock.freeTextAllowed ? (
          <ChoiceFree id="clarification-dock-free" data-testid="clarification-dock-free">
            <ChoiceFreeTextarea
              aria-label="Add your own answer"
              data-testid="clarification-dock-text-input"
              disabled={dock.isSubmitting}
              onChange={event => dock.setText(event.target.value)}
              placeholder="Add your own answer…"
              rows={2}
              value={dock.text}
            />
          </ChoiceFree>
        ) : null}
        <ChoiceFreeBar className="mt-2">
          <span className="flex-1" />
          <Button
            variant="primary"
            data-testid="clarification-dock-submit"
            disabled={!dock.canSubmitChoices}
            onClick={dock.submitChoices}
          >
            Send answer
          </Button>
        </ChoiceFreeBar>
      </>
    );
  }

  return (
    <>
      <ChoiceList aria-label="Answer choices" data-testid="clarification-dock-choices">
        {indexedChoices(dock.choices).map(({ choice, index, key }) => (
          <ChoiceRow
            key={key}
            data-testid="clarification-dock-choice"
            data-choice-index={index}
            aria-pressed={dock.submittedChoice === index}
            disabled={dock.isSubmitting}
            onClick={() => dock.submitChoice(index)}
          >
            {index < dock.choiceKeyLimit ? <ChoiceKey>{index + 1}</ChoiceKey> : null}
            {choice}
          </ChoiceRow>
        ))}
        {dock.freeTextAllowed ? (
          <ChoiceRow
            data-testid="clarification-dock-other"
            aria-expanded={freeTextOpen}
            aria-controls="clarification-dock-free"
            disabled={dock.isSubmitting}
            onClick={onToggleFreeText}
          >
            Something else…
          </ChoiceRow>
        ) : null}
      </ChoiceList>
      <ClarificationTruncatedNotice count={truncatedChoices} id={truncatedNoticeId} />
      {dock.freeTextAllowed && freeTextOpen ? <ClarificationFreeText dock={dock} /> : null}
    </>
  );
}

/**
 * The pending clarification as a composer-docked decision card led by its
 * identity well. Bounded
 * questions answer as 30px choice rows on digit keys 1–9; a question with no
 * choices renders the quiet free-text form (Enter submits, Shift+Enter breaks).
 * The deadline hint is static — the broker enforces the timeout server-side.
 * Submitting and retryable errors render as quiet dock status lines.
 *
 * The question keeps the agent's line breaks and scrolls inside a dock bounded
 * to half the viewport; when the answers alone outgrow it, they scroll too while
 * the head keeps a readable minimum. On viewports too short even for those
 * floors, the dock itself scrolls rather than overlapping the composer. The head chevron collapses the dock to the question's
 * first line; it always mounts expanded, and the host keys it by request id,
 * so a collapse lasts only until that question resolves. Digit keys still
 * answer while collapsed.
 */
export function ClarificationDock({
  enabled = true,
  clarification,
  sessionId,
  workspaceId,
  countLabel,
  onResolved,
}: ClarificationDockProps) {
  const dock = useClarificationDock({
    clarification,
    enabled,
    sessionId,
    workspaceId,
    onResolved,
  });
  const deadlineHint = formatClarifyDeadline(clarification.deadline);
  const truncatedChoices = clarification.truncated_choices ?? 0;

  const [expanded, setExpanded] = useState(true);
  const [freeTextOpen, setFreeTextOpen] = useState(false);
  const hasMeta = Boolean(countLabel || deadlineHint);
  // Several docks can render at once, so the truncation notice needs an
  // instance-specific id: a shared one would point a question at another
  // question's option count.
  const truncatedNoticeId = `${useId()}-truncated`;
  const describedBy = truncatedChoices > 0 ? truncatedNoticeId : undefined;

  const toggleFreeText = () => setFreeTextOpen(open => !open);

  return (
    <Dock
      data-testid="clarification-dock"
      data-expanded={expanded}
      role="region"
      aria-label="Clarification question"
      className="@container max-h-[50dvh] overflow-y-auto"
    >
      <Collapsible className="contents" open={expanded} onOpenChange={setExpanded}>
        <Dock.Head
          className={cn(
            "grid min-h-6.5 shrink-[100] grid-cols-[auto_minmax(0,1fr)_auto] grid-rows-[minmax(0,1fr)_auto] items-start gap-x-2.5 gap-y-1",
            "@md:grid-cols-[auto_minmax(0,1fr)_auto_auto] @md:grid-rows-[minmax(0,1fr)]",
            // The question gives up height before the answers (shrink weight); its floor keeps
            // the well row readable, plus the count/deadline row on narrow docks.
            hasMeta && "min-h-[2.625rem] @md:min-h-6.5"
          )}
        >
          <KindIcon
            data-testid="clarification-dock-well"
            icon={MessageCircleQuestion}
            tone="well"
            className="col-start-1 row-start-1"
          />
          <ClarificationQuestionTitle
            expanded={expanded}
            question={clarification.question}
            describedBy={describedBy}
          />
          {hasMeta ? (
            <div className="col-start-2 row-start-2 flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 @md:col-start-3 @md:row-start-1 @md:h-6.5">
              {countLabel ? <Dock.Count>{countLabel}</Dock.Count> : null}
              {deadlineHint ? (
                <Dock.Deadline
                  data-testid="clarification-dock-deadline"
                  className="ml-0 text-subtle"
                >
                  times out {deadlineHint}
                </Dock.Deadline>
              ) : null}
            </div>
          ) : null}
          <div className="col-start-3 row-start-1 flex h-6.5 items-center @md:col-start-4">
            <CollapsibleTrigger
              aria-label={expanded ? "Collapse question" : "Expand question"}
              data-testid="clarification-dock-toggle"
              render={<Button variant="ghost" size="icon-xs" />}
            >
              {expanded ? <ChevronDown aria-hidden="true" /> : <ChevronUp aria-hidden="true" />}
            </CollapsibleTrigger>
          </div>
        </Dock.Head>
        <CollapsibleContent className="min-h-0 overflow-y-auto">
          <ClarificationAnswers
            dock={dock}
            freeTextOpen={freeTextOpen}
            onToggleFreeText={toggleFreeText}
            truncatedChoices={truncatedChoices}
            truncatedNoticeId={truncatedNoticeId}
          />
        </CollapsibleContent>
      </Collapsible>
      {dock.isSubmitting ? (
        <Dock.Status role="status" data-testid="clarification-dock-status">
          Sending your answer…
        </Dock.Status>
      ) : null}
      {dock.errorMessage ? (
        <Dock.Status tone="destructive" role="alert" data-testid="clarification-dock-error">
          {dock.errorMessage}
        </Dock.Status>
      ) : null}
    </Dock>
  );
}
