/** Icon, color and word of each message kind. */
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";

import {
  ArrowRightLeft,
  CircleCheck,
  CircleHelp,
  Gavel,
  type LucideIcon,
  MessageSquare,
  TriangleAlert,
} from "../../../icons";
import { cn } from "../../../lib/utils";
import type { TalkKind } from "./talk-types";

interface KindLook {
  icon: LucideIcon;
  className: string;
  word: typeof m.ui_trace_charts_message_note;
}

const KIND_LOOK: Record<TalkKind, KindLook> = {
  question: {
    icon: CircleHelp,
    className: "text-group-1",
    word: m.ui_trace_charts_message_question,
  },
  decision: {
    icon: Gavel,
    className: "text-brand-strong",
    word: m.ui_trace_charts_message_decision,
  },
  handoff: {
    icon: ArrowRightLeft,
    className: "text-group-2",
    word: m.ui_trace_charts_message_handoff,
  },
  problem: {
    icon: TriangleAlert,
    className: "text-destructive",
    word: m.ui_trace_charts_message_problem,
  },
  result: {
    icon: CircleCheck,
    className: "text-success",
    word: m.ui_trace_charts_message_result,
  },
  note: {
    icon: MessageSquare,
    className: "text-muted-foreground",
    word: m.ui_trace_charts_message_note,
  },
};

export interface TalkKindIconProps {
  kind: TalkKind;
  /** Shows the word of the kind after the icon. */
  withWord?: boolean;
  className?: string;
}

export function TalkKindIcon({ kind, withWord = false, className }: TalkKindIconProps) {
  const locale = useLocale();
  const look = KIND_LOOK[kind];
  const Icon = look.icon;
  if (withWord) {
    return (
      <span
        className={cn(
          "inline-flex shrink-0 items-center gap-1.5 text-meta font-medium",
          look.className,
          className
        )}
      >
        <Icon aria-hidden="true" className="size-3.5" />
        {look.word({}, { locale })}
      </span>
    );
  }
  return (
    <Icon
      aria-label={look.word({}, { locale })}
      className={cn("size-3.5 shrink-0", look.className, className)}
      role="img"
    />
  );
}
