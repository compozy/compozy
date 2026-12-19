import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Check, ChevronDown, ChevronUp, Clock, RotateCcw, X } from "@compozy/ui/icons";

import { Button, Receipt } from "@compozy/ui";

import { clarifyAnsweredItems, type ClarifyEventView } from "@/systems/session/lib/clarify-event";

export interface ClarificationReceiptProps {
  view: ClarifyEventView;
  /**
   * Why a canceled question ended without an answer when the durable interaction
   * row says so: `restart` = CompozyOS restarted before anyone answered.
   */
  cause?: "restart";
}

function questionCount(view: ClarifyEventView): number {
  return Math.max(1, view.request.questions?.length ?? 0);
}

/** The sent answers behind a View toggle: each question with the answer it got. */
function AnsweredReceipt({ view }: { view: ClarifyEventView }) {
  const locale = useLocale();

  const [expanded, setExpanded] = useState(false);
  const total = questionCount(view);
  const items = clarifyAnsweredItems(view);
  const ToggleIcon = expanded ? ChevronUp : ChevronDown;
  return (
    <div className="flex min-w-0 flex-col gap-2" data-testid="clarification-receipt-group">
      <div className="flex items-center gap-1">
        <Receipt
          data-status={view.status}
          data-testid="clarification-receipt"
          icon={<Check />}
          tone="allowed"
        >
          <b>
            {total === 1
              ? m.transcript_answer_sent({}, { locale })
              : m.transcript_total_answers_sent({ total }, { locale })}
          </b>
        </Receipt>
        <Button
          aria-expanded={expanded}
          data-testid="clarification-receipt-toggle"
          onClick={() => setExpanded(!expanded)}
          size="xs"
          variant="quiet"
        >
          {expanded ? m.transcript_hide({}, { locale }) : m.transcript_view({}, { locale })}{" "}
          <ToggleIcon aria-hidden="true" />
        </Button>
      </div>
      {/* Hidden, not unmounted: the answers stay part of the durable record in the DOM. */}
      <dl
        className="divide-y divide-line rounded-lg bg-card px-4 shadow-card"
        data-testid="clarification-receipt-details"
        hidden={!expanded}
      >
        {items.map(item => (
          <div className="py-2 text-small-body" key={item.id}>
            <dt className="wrap-anywhere whitespace-pre-line text-muted-foreground">
              {item.question}
            </dt>
            <dd
              className="mt-0.5 wrap-anywhere whitespace-pre-wrap text-fg"
              data-testid="clarification-receipt-answer"
            >
              {item.answer ?? m.transcript_no_answer({}, { locale })}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

/**
 * Truthful receipt for a terminal clarification, from durable historical
 * evidence — never invents an answer for a timeout or cancel. Sent answers sit
 * behind a View toggle with each question. Static timeline entry, not a live
 * region: bulk-loading a transcript full of receipts must not fire a burst of
 * announcements.
 */
export function ClarificationReceipt({ view, cause }: ClarificationReceiptProps) {
  const locale = useLocale();

  if (view.status === "pending") {
    return null;
  }
  const single = questionCount(view) === 1;
  const question = view.request.question;

  if (view.status === "canceled" && cause === "restart") {
    return (
      <Receipt
        tone="neutral"
        wrap
        icon={<RotateCcw />}
        data-status={view.status}
        data-cause={cause}
        data-testid="clarification-receipt"
      >
        <b>
          {single
            ? m.transcript_question_not_answered({}, { locale })
            : m.transcript_questions_not_answered({}, { locale })}
        </b>{" "}
        {m.transcript_compozy_os_restarted_before_you_answered({}, { locale })} {question}
      </Receipt>
    );
  }

  if (view.status === "resolved") {
    return <AnsweredReceipt view={view} />;
  }

  if (view.status === "timed_out") {
    return (
      <Receipt
        tone="neutral"
        wrap
        icon={<Clock />}
        data-status={view.status}
        data-testid="clarification-receipt"
      >
        <b>
          {single
            ? m.transcript_question_timed_out({}, { locale })
            : m.transcript_questions_timed_out({}, { locale })}
        </b>{" "}
        {m.transcript_no_answer_before_the_deadline({}, { locale })} {question}
      </Receipt>
    );
  }

  return (
    <Receipt
      tone="neutral"
      wrap
      icon={<X />}
      data-status={view.status}
      data-testid="clarification-receipt"
    >
      <b>
        {single
          ? m.transcript_question_canceled({}, { locale })
          : m.transcript_questions_canceled({}, { locale })}
      </b>{" "}
      {m.transcript_nothing_sent({}, { locale })} {question}
    </Receipt>
  );
}
