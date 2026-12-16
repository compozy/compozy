import { Ban, TriangleAlert } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, Button } from "@compozy/ui";

import type { StatusLabelLaneNoticeModel } from "../../hooks/use-sessions-board-status-label-lanes";

/** Per-source catalog, head, unsupported, offline, and partial-count notices for Status label swimlanes. */
export function SessionsBoardStatusLabelLaneNotices({
  notices,
  hasLanes,
  allOffline,
  onRetryCatalogs,
  onRetryHeads,
}: {
  notices: StatusLabelLaneNoticeModel;
  hasLanes: boolean;
  allOffline: boolean;
  onRetryCatalogs: () => void;
  onRetryHeads: () => void;
}) {
  return (
    <>
      {notices.catalogFailedNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-2"
          data-testid="board-label-lanes-catalog-error"
          role="alert"
          variant="destructive"
        >
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            Couldn&rsquo;t load session label definitions from{" "}
            {notices.catalogFailedNames.join(", ")}.
          </AlertDescription>
          <AlertActions>
            <Button
              data-testid="board-label-lanes-catalog-retry"
              onClick={onRetryCatalogs}
              size="xs"
              type="button"
              variant="secondary"
            >
              Retry
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
      {notices.headFailedNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-2"
          data-testid="board-label-lanes-error"
          role="alert"
          variant="destructive"
        >
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            Couldn&rsquo;t load session label groups from {notices.headFailedNames.join(", ")}.
          </AlertDescription>
          <AlertActions>
            <Button
              data-testid="board-label-lanes-retry"
              onClick={onRetryHeads}
              size="xs"
              type="button"
              variant="secondary"
            >
              Retry
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
      {notices.deniedNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-2"
          data-testid="board-label-lanes-denied"
          role="status"
          variant="warning"
        >
          <Ban aria-hidden="true" />
          <AlertDescription>
            {notices.catalogDeniedNames.length > 0 && notices.headDeniedNames.length === 0
              ? `Access denied for session label definitions on ${notices.catalogDeniedNames.join(", ")}.`
              : `Access denied for ${notices.deniedNames.join(", ")}.`}
          </AlertDescription>
        </Alert>
      ) : null}
      {notices.catalogUnsupportedNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-1.5"
          data-testid="board-label-lanes-unsupported"
          role="status"
        >
          <AlertDescription>
            Not counted &mdash; {notices.catalogUnsupportedNames.join(", ")} doesn&rsquo;t support
            session labels yet.
          </AlertDescription>
        </Alert>
      ) : null}
      {!allOffline && notices.offlineNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-1.5"
          data-testid="board-label-lanes-offline"
          role="status"
        >
          <AlertDescription>
            Offline cached view &mdash; not counted: {notices.offlineNames.join(", ")}.
          </AlertDescription>
        </Alert>
      ) : null}
      {notices.uncountedNames.length > 0 && hasLanes ? (
        <Alert
          className="w-auto px-2.5 py-1.5"
          data-testid="board-label-lanes-uncounted"
          role="status"
        >
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            Partial counts · Not counted: {notices.uncountedNames.join(", ")}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}
