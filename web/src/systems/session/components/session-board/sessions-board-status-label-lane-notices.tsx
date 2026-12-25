import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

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
            {m.session_board_couldnt_load_session_label_definitions_from({}, { locale })}{" "}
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
              {m.session_board_retry({}, { locale })}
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
            {m.session_board_couldnt_load_session_label_groups_from({}, { locale })}{" "}
            {notices.headFailedNames.join(", ")}.
          </AlertDescription>
          <AlertActions>
            <Button
              data-testid="board-label-lanes-retry"
              onClick={onRetryHeads}
              size="xs"
              type="button"
              variant="secondary"
            >
              {m.session_board_retry({}, { locale })}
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
              ? m.session_board_access_denied_for_session_label_definitions_on_value(
                  { value: notices.catalogDeniedNames.join(", ") },
                  { locale }
                )
              : m.session_board_access_denied_for_value(
                  { value: notices.deniedNames.join(", ") },
                  { locale }
                )}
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
            {m.session_board_not_counted({}, { locale })}{" "}
            {notices.catalogUnsupportedNames.join(", ")}{" "}
            {m.session_board_doesnt_support_session_labels_yet({}, { locale })}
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
            {m.session_board_offline_cached_view_not_counted({}, { locale })}{" "}
            {notices.offlineNames.join(", ")}.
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
            {m.session_board_partial_counts_not_counted({}, { locale })}{" "}
            {notices.uncountedNames.join(", ")}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}
