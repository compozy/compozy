import { useTeamNews } from "../../../hooks/use-team-news";
import type { TeamRun } from "../../../lib/team-run/types";

/** Tells a screen reader about a new item for the operator and the end of the run, in each tab. */
export function TeamNews({ run }: { run: TeamRun }) {
  return (
    <p className="sr-only" data-testid="team-news" role="status">
      {useTeamNews(run)}
    </p>
  );
}
