/**
 * Says for a short time what became of the last answer. The card of the session is already gone, so
 * the words stand at the top of the map. The pointer goes through them.
 */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";

import { cn } from "@compozy/ui";

import type { AnswerNews } from "./hooks/use-answers";
import { PLATE } from "./plate";
import { SessionAvatar } from "./session-avatar";

const SHOWN_MS = 4_000;
const AVATAR = 20;

export function AnswerNotice({ news }: { news: AnswerNews | null }) {
  const locale = useLocale();
  const [past, setPast] = useState<AnswerNews | null>(null);
  useEffect(() => {
    if (!news) return;
    const timer = window.setTimeout(() => setPast(news), SHOWN_MS);
    return () => window.clearTimeout(timer);
  }, [news]);
  const shown = news === past ? null : news;
  const say = shown?.result === "answered" ? m.fleet_answer_sent : m.fleet_answer_elsewhere;
  return (
    <div
      className="pointer-events-none absolute inset-x-0 top-14 flex justify-center px-4"
      data-testid="fleet-answer-notice"
      role="status"
    >
      {shown ? (
        <span className={cn(PLATE, "flex min-w-0 items-center gap-2 px-3 py-2 text-body text-fg")}>
          <SessionAvatar online session={shown.session} size={AVATAR} />
          <span className="min-w-0 truncate">
            {say({ session: shown.session.title }, { locale })}
          </span>
        </span>
      ) : null}
    </div>
  );
}
