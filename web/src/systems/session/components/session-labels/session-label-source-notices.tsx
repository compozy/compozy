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
   * When true, renders a concise partial-count indicator listing every non-`ok` source.
   * Useful on surfaces whose footer does not already include label-catalog failures in `Not counted`.
   */
  showUncountedSummary?: boolean;
  /** Optional set of computer IDs whose failures are already rendered elsewhere (avoids duplicates). */
  excludeFailedComputerIds?: ReadonlySet<string>;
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
}: SessionLabelSourceNoticesProps) {
  const queryClient = useContext(QueryClientContext);
  if (!health.active) return null;

  const failed = excludeFailedComputerIds
    ? health.failed.filter(item => !excludeFailedComputerIds.has(item.computerId))
    : health.failed;

  const hasVisibleNotice =
    health.loading.length > 0 ||
    failed.length > 0 ||
    health.forbidden.length > 0 ||
    health.unsupported.length > 0 ||
    (showUncountedSummary && health.uncountedNames.length > 0);

  if (!hasVisibleNotice) return null;

  const resolveRetry = (item: LabelSourceFailedItem): (() => void) | undefined => {
    if (item.retry) return item.retry;
    if (!queryClient) return undefined;
    const keys = sessionKeys.forComputer(item.computerId);
    const queryKey = item.profileId
      ? keys.labelCatalogForProfile(item.profileId)
      : keys.labelCatalogs();
    return () => {
      void queryClient.refetchQueries({ queryKey });
    };
  };

  return (
    <div
      className="flex flex-col gap-1"
      data-testid={`${testIdPrefix}-label-source-notices`}
      role="region"
      aria-label="Label source status"
    >
      {health.loading.map(item => (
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
              Couldn’t load labels from {item.label}.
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
          Label access on {item.label} was denied. Its sessions are hidden from this label view.
        </SessionListComputerNote>
      ))}

      {health.unsupported.map(item => (
        <SessionListComputerNote
          key={`unsupported:${item.sourceKey}`}
          icon={TriangleAlert}
          testId={`${testIdPrefix}-label-source-unsupported-${sourceTestIdSuffix(item)}`}
          tone="warning"
        >
          Update CompozyOS on {item.label} to load labels in this view.
        </SessionListComputerNote>
      ))}

      {showUncountedSummary && health.uncountedNames.length > 0 ? (
        <SessionListComputerNote
          icon={health.offline.length > 0 && !health.hasIssues ? WifiOff : TriangleAlert}
          testId={`${testIdPrefix}-label-sources-uncounted`}
        >
          Partial counts · Not counted: {health.uncountedNames.join(", ")}
        </SessionListComputerNote>
      ) : null}
    </div>
  );
}
