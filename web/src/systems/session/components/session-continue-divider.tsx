import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRightLeft, GitFork } from "@compozy/ui/icons";

import { Button, Empty, Separator } from "@compozy/ui";

import type { SessionOriginView } from "../lib/session-origin";

export interface SessionContinueDividerProps {
  origin: SessionOriginView;
  onOpenSource?: (sessionId: string) => void;
}

/**
 * The boundary before a derived child's own first message: one hairline with
 * the pill's words. What the child inherited is drawn above it as a collapsed,
 * read-only block read from the source (#1885); everything below is its own.
 */
export function SessionContinueDivider({ origin, onOpenSource }: SessionContinueDividerProps) {
  const Glyph = origin.kind === "fork" ? GitFork : ArrowRightLeft;
  const label = `${origin.verb} ${origin.dividerSubject}`;
  const linked = origin.linkable && onOpenSource !== undefined;
  const words = (
    <>
      <Glyph aria-hidden="true" className="size-3 shrink-0 text-subtle" />
      <span className="max-w-[36ch] truncate">{label}</span>
    </>
  );
  return (
    <Separator
      aria-label={label}
      className="pt-2 pb-3.5"
      data-kind={origin.kind}
      data-link={linked ? "true" : "false"}
      data-testid="session-origin-divider"
      label={
        linked ? (
          <Button
            className="h-auto max-w-full gap-1.5 px-0 text-fg-2"
            data-testid="session-origin-divider-link"
            onClick={() => onOpenSource(origin.parentSessionId)}
            size="xs"
            type="button"
            variant="link"
          >
            {words}
          </Button>
        ) : (
          <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
            {words}
          </span>
        )
      }
      labelClassName="flex min-w-0 normal-case tracking-normal"
      lineClassName="bg-line-soft"
    />
  );
}

const EMPTY_CHILD_DESCRIPTION = (locale: Locale) =>
  ({
    get continue() {
      return m.session_dialogs_the_conversation_carried_over_is_sent_with_your({}, { locale });
    },
    get fork() {
      return m.session_dialogs_the_conversation_up_to_the_fork_point_is({}, { locale });
    },
  }) as const;

/** A native clone already holds the source's conversation in the agent's own session. */
const getNativeCloneDescription = m.session_dialogs_the_agent_already_holds_the_conversation_up_to;

export interface SessionContinueEmptyChildProps extends SessionContinueDividerProps {
  /** The child was seeded by a native clone rather than the carried replay. */
  nativeClone?: boolean;
}

/** A derived child before its first message: the divider, then a compact empty state. */
export function SessionContinueEmptyChild({
  origin,
  onOpenSource,
  nativeClone = false,
}: SessionContinueEmptyChildProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col" data-testid="session-thread-empty">
      <SessionContinueDivider onOpenSource={onOpenSource} origin={origin} />
      <Empty
        description={
          nativeClone && origin.kind === "fork"
            ? getNativeCloneDescription({}, { locale })
            : EMPTY_CHILD_DESCRIPTION(locale)[origin.kind]
        }
        fill={false}
        icon={origin.kind === "fork" ? GitFork : ArrowRightLeft}
        size="compact"
        title={m.session_dialogs_nothing_said_here_yet({}, { locale })}
      />
    </div>
  );
}
