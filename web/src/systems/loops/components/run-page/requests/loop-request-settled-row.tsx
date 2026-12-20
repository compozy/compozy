import {
  isLoopRequestDecision,
  LOOP_REQUEST_DECISION_LABEL,
} from "../../../lib/loop-request-vocabulary";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { cn, formatRelativeTime, StateGlyph } from "@compozy/ui";

import type { LoopRequestView } from "../../../lib/loop-request-model";

export interface LoopRequestSettledRowProps {
  view: LoopRequestView;
  withDivider?: boolean;
}

/** A request that can no longer be answered: the recorded outcome, never a form. */
export function LoopRequestSettledRow({ view, withDivider }: LoopRequestSettledRowProps) {
  const locale = useLocale();

  return (
    <div
      className={cn("flex items-start gap-3 px-4 py-3", withDivider && "border-t border-line-soft")}
      data-testid="loop-request-resolution"
    >
      <StateGlyph className="mt-1" state={view.signal.glyph} />
      <div className="min-w-0 flex-1">
        <div className="text-ws-name font-medium text-fg">
          {view.request.prompt === "" ? view.title : view.request.prompt}
        </div>
        <p className="mt-0.5 max-w-[62ch] text-form-hint leading-relaxed text-subtle">
          {outcomeSentence(view, locale)}
        </p>
      </div>
      {view.resolution?.at ? (
        <span className="shrink-0 pt-0.5 font-mono text-mono-id whitespace-nowrap text-subtle">
          {formatRelativeTime(view.resolution.at, undefined, locale)}
        </span>
      ) : null}
    </div>
  );
}

function outcomeSentence(view: LoopRequestView, locale = getLocale()): string {
  if (view.state === "pending")
    return m.loops_the_run_ended_before_this_request_was_answered({}, { locale });
  if (view.state === "expired")
    return m.loops_the_deadline_passed_before_this_request_was_answered({}, { locale });
  const actor = [view.resolution?.actorKind, view.resolution?.actorId].filter(Boolean).join(" ");
  const decision = view.resolution?.decision ?? "";
  const answered =
    locale === "pt-BR" && isLoopRequestDecision(decision)
      ? LOOP_REQUEST_DECISION_LABEL(locale)[decision]
      : decision;
  if (view.state === "canceled") {
    return actor === ""
      ? m.loops_this_request_was_canceled({}, { locale })
      : m.loops_actor_canceled_this_request({ actor }, { locale });
  }
  if (actor !== "" && answered !== "")
    return m.loops_actor_answered_with_answered({ actor, answered }, { locale });
  if (actor !== "") return m.loops_actor_answered_this_request({ actor }, { locale });
  if (answered !== "") return m.loops_answered_with_answered({ answered }, { locale });
  return m.loops_someone_else_answered_this_request({}, { locale });
}
