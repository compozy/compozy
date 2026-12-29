/** Tells a screen reader about a new session that needs the owner. Nobody sees it. */
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";

import type { FleetSnapshot } from "../contract";
import { computerById, needsYou } from "../lib/selectors";
import { AttentionNews, type News } from "./attention-news";

export function AttentionLive({ snapshot }: { snapshot: FleetSnapshot }) {
  const locale = useLocale();
  const [source] = useState(() => new AttentionNews());
  const [news, setNews] = useState<News | null>(null);
  useEffect(() => {
    const unsubscribe = source.listen(setNews);
    return () => unsubscribe();
  }, [source]);
  useEffect(() => {
    source.update(
      needsYou(snapshot).map(({ id, title, question, interaction, computerId }) => ({
        key: `${id}:${interaction?.id ?? question ?? ""}`,
        title,
        computer: computerById(snapshot, computerId)?.name ?? computerId,
      }))
    );
  }, [source, snapshot]);
  return (
    <div aria-live="polite" className="sr-only" role="status">
      {news ? (
        <span key={news.id}>
          {news.count > 1
            ? m.fleet_stage_news_other({ count: news.count }, { locale })
            : m.fleet_stage_news_one(
                { title: news.ask.title, computer: news.ask.computer },
                { locale }
              )}
        </span>
      ) : null}
    </div>
  );
}
