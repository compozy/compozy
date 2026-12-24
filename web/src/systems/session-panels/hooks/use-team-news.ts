import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { needsCountText, outcomeWord } from "../lib/team-run/state-sentence";
import type { TeamRun } from "../lib/team-run/types";

type News = { kind: "needs"; count: number } | { kind: "finished" };

/**
 * What changed for the operator since the panel opened: a new item, or the end of the run. The first
 * tree and a frame without a change give no news. The badge has the count also in another tab.
 */
export function useTeamNews(run: TeamRun): string {
  const locale = useLocale();
  const needs = run.tabs.find(tab => tab.id === "overview")?.badge ?? 0;
  const finished = run.state === "finished";
  const [seen, setSeen] = useState<{ needs: number; finished: boolean; news?: News }>({
    needs,
    finished,
  });
  if (seen.needs !== needs || seen.finished !== finished) {
    let news: News | undefined;
    if (finished) news = seen.finished ? seen.news : { kind: "finished" };
    else if (needs > seen.needs) news = { kind: "needs", count: needs };
    setSeen({ needs, finished, news });
  }
  if (!seen.news) return "";
  return seen.news.kind === "finished"
    ? `${run.title}: ${outcomeWord(run.result?.outcome, locale)}`
    : needsCountText(seen.news.count, locale);
}
