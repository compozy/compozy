import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { Ban, TriangleAlert, WifiOff } from "@compozy/ui/icons";
import { QueryClientContext } from "@tanstack/react-query";
import { useContext } from "react";

import { ScopedComputerError, ScopedComputerSkeleton } from "@/systems/computers";

import { sessionKeys } from "../../lib/query-keys";
import type {
  LabelSourceFailedItem,
  LabelSourceHealthSummary,
} from "../../lib/session-label-source-health";
import { SessionListComputerNote } from "../session-list/session-list-computer-note";

export interface SessionLabelSourceNoticesProps {
  health: LabelSourceHealthSummary;
  testIdPrefix: string;
  /**
   * When true, renders a concise partial-count indicator listing every non-`ok` source
   * not already covered by `excludeUncountedNames`.
   */
  showUncountedSummary?: boolean;
  /** Optional computer IDs whose failures are already rendered elsewhere (avoids duplicates). */
  excludeFailedComputerIds?: ReadonlySet<string>;
  /** Optional computer IDs whose loading skeletons are already rendered elsewhere. */
  excludeLoadingComputerIds?: ReadonlySet<string>;
  /** Optional computer names already listed in the footer's `Not counted` line. */
  excludeUncountedNames?: ReadonlySet<string>;
}

function sourceTestIdSuffix(item: { computerId: string; profileId: string }): string {
  return item.profileId ? `${item.computerId}-${item.profileId}` : item.computerId;
}

/**
 * Shared label-catalog source health notices for List and Board (`#112`, `#117`, `#122`).
 * Mount ONCE per surface (never per bucket/column) so loading, retryable failures, denials,
 * unsupported daemons, and partial counts remain distinct and recoverable.
 */
export function SessionLabelSourceNotices({
  health,
  testIdPrefix,
  showUncountedSummary = true,
  excludeFailedComputerIds,
  excludeLoadingComputerIds,
  excludeUncountedNames,
}: SessionLabelSourceNoticesProps) {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  if (!health.active) return null;

  const loading = excludeLoadingComputerIds
    ? health.loading.filter(item => !excludeLoadingComputerIds.has(item.computerId))
    : health.loading;
  const failed = excludeFailedComputerIds
    ? health.failed.filter(item => !excludeFailedComputerIds.has(item.computerId))
    : health.failed;
  const uncountedNames = excludeUncountedNames
    ? health.uncountedNames.filter(name => !excludeUncountedNames.has(name))
    : health.uncountedNames;

  const hasVisibleNotice =
    loading.length > 0 ||
    failed.length > 0 ||
    health.forbidden.length > 0 ||
    health.unsupported.length > 0 ||
    (showUncountedSummary && uncountedNames.length > 0);

  if (!hasVisibleNotice) return null;

  const resolveRetry = (item: LabelSourceFailedItem): (() => void) | undefined => {
    if (item.retry) return item.retry;
    if (!queryClient) return undefined;
    const keys = sessionKeys.forComputer(item.computerId);
    const queryKey = keys.labelCatalog(item.profileId.trim(), false);
    return () => {
      void queryClient.refetchQueries({ queryKey, exact: true });
    };
  };

  return (
    <div
      className="flex flex-col gap-1"
      data-testid={`${testIdPrefix}-label-source-notices`}
      role="region"
      aria-label={m.session_labels_label_source_status({}, { locale })}
    >
      {loading.map(item => (
        <div
          key={`loading:${item.sourceKey}`}
          data-testid={`${testIdPrefix}-label-source-loading-${sourceTestIdSuffix(item)}`}
        >
          <ScopedComputerSkeleton
            className="mx-1"
            computerId={item.computerId}
            computerName={item.label}
          />
        </div>
      ))}

      {failed.map(item => {
        const onRetry = resolveRetry(item);
        const suffix = sourceTestIdSuffix(item);
        if (!onRetry) {
          return (
            <SessionListComputerNote
              key={`failed:${item.sourceKey}`}
              icon={TriangleAlert}
              testId={`${testIdPrefix}-label-source-failed-${suffix}`}
              tone="warning"
            >
              {m.session_labels_couldnt_load_labels_from({}, { locale })} {item.label}.
            </SessionListComputerNote>
          );
        }
        return (
          <div
            key={`failed:${item.sourceKey}`}
            data-testid={`${testIdPrefix}-label-source-failed-${suffix}`}
          >
            <ScopedComputerError
              className="mx-1"
              computerId={item.computerId}
              computerName={item.label}
              onRetry={onRetry}
            />
          </div>
        );
      })}

      {health.forbidden.map(item => (
        <SessionListComputerNote
          key={`forbidden:${item.sourceKey}`}
          icon={Ban}
          testId={`${testIdPrefix}-label-source-forbidden-${sourceTestIdSuffix(item)}`}
          tone="warning"
        >
          {m.session_labels_label_access_on({}, { locale })} {item.label}{" "}
          {m.session_labels_was_denied_its_sessions_are_hidden_from_this({}, { locale })}
        </SessionListComputerNote>
      ))}

      {health.unsupported.map(item => (
        <SessionListComputerNote
          key={`unsupported:${item.sourceKey}`}
          icon={TriangleAlert}
          testId={`${testIdPrefix}-label-source-unsupported-${sourceTestIdSuffix(item)}`}
          tone="warning"
        >
          {m.session_labels_update_compozy_os_on({}, { locale })} {item.label}{" "}
          {m.session_labels_to_load_labels_in_this_view({}, { locale })}
        </SessionListComputerNote>
      ))}

      {showUncountedSummary && uncountedNames.length > 0 ? (
        <SessionListComputerNote
          icon={health.offline.length > 0 && !health.hasIssues ? WifiOff : TriangleAlert}
          testId={`${testIdPrefix}-label-sources-uncounted`}
        >
          {m.session_labels_partial_counts_not_counted({}, { locale })} {uncountedNames.join(", ")}
        </SessionListComputerNote>
      ) : null}
    </div>
  );
}
