import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Info, Trash2 } from "@compozy/ui/icons";
import { Alert, AlertDescription, AlertTitle, Spinner } from "@compozy/ui";
import {
  cleanupDetail,
  cleanupHeadline,
  emptyReason,
  plural,
  type CleanupImpact,
  type CleanupOptions,
} from "../../lib/archived-cleanup-model";
import { CountBadge } from "./archived-cleanup-fields";

/** Per project, busiest first; the long tail folds into one phrase. */
function ProjectBreakdown({ impact }: { impact: CleanupImpact }) {
  const locale = useLocale();

  const shown = impact.projects.slice(0, 4);
  const rest = impact.projects.slice(4);
  const restCount = rest.reduce((sum, item) => sum + item.sessions, 0);
  return (
    <ul className="mt-1.5 flex flex-wrap gap-x-3 gap-y-1 text-meta">
      {shown.map(item => (
        <li className="flex items-baseline gap-1" key={item.project}>
          <span className="text-fg-2">{item.project}</span>
          <CountBadge count={item.sessions} />
        </li>
      ))}
      {rest.length > 0 ? (
        <li className="flex items-baseline gap-1">
          <span className="text-fg-2">
            {plural(
              rest.length,
              m.session_sidebar_more_project({}, { locale }),
              m.session_sidebar_more_projects({}, { locale }),
              locale
            )}
          </span>
          <CountBadge count={restCount} />
        </li>
      ) : null}
    </ul>
  );
}

/** The live answer to "what happens if I press it", and the one warning the run needs. */
export function ImpactPreview({
  options,
  impact,
  error,
  acrossProjects,
}: {
  options: CleanupOptions;
  impact?: CleanupImpact;
  error?: string | null;
  acrossProjects: boolean;
}) {
  const locale = useLocale();

  if (error) {
    return (
      <Alert data-testid="archived-cleanup-preview" role="status" variant="destructive">
        <Info />
        <AlertTitle>{m.session_sidebar_couldnt_count_archived_sessions({}, { locale })}</AlertTitle>
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    );
  }
  if (!impact) {
    return (
      <Alert data-testid="archived-cleanup-preview" role="status">
        <Spinner />
        <AlertTitle>{m.session_sidebar_counting_archived_sessions({}, { locale })}</AlertTitle>
      </Alert>
    );
  }
  if (impact.total === 0) {
    return (
      <Alert data-testid="archived-cleanup-preview" role="status">
        <Info />
        <AlertTitle>{m.session_sidebar_nothing_to_delete({}, { locale })}</AlertTitle>
        <AlertDescription>{emptyReason(options, locale)}</AlertDescription>
      </Alert>
    );
  }
  const kept =
    impact.keptLive > 0
      ? m.session_sidebar_kept_children(
          {
            children: plural(
              impact.keptLive,
              m.session_sidebar_child_session_is({}, { locale }),
              m.session_sidebar_child_sessions_are({}, { locale }),
              locale
            ),
            kept:
              impact.keptLive === 1
                ? m.session_sidebar_it_stays({}, { locale })
                : m.session_sidebar_they_stay({}, { locale }),
          },
          { locale }
        )
      : "";
  return (
    <Alert data-testid="archived-cleanup-preview" role="status" variant="destructive">
      <Trash2 />
      <AlertTitle className="tabular-nums">{cleanupHeadline(impact, locale)}</AlertTitle>
      <AlertDescription className="tabular-nums">
        {cleanupDetail(options.what, impact, kept, locale)}
        {acrossProjects && impact.projects.length > 1 ? <ProjectBreakdown impact={impact} /> : null}
      </AlertDescription>
    </Alert>
  );
}
