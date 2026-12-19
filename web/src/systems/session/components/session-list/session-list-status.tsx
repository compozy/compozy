import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert, WifiOff } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, Button } from "@compozy/ui";

import type { SessionListViewModel } from "../../hooks/use-session-list-view";

/** What the list can't currently vouch for: the stream, the catalog, and the folders. */
export function SessionListStatus({
  disconnected,
  view,
}: {
  disconnected: boolean;
  view: SessionListViewModel;
}) {
  const locale = useLocale();

  // Label sections report the failed group and own its retry action.
  const flatCatalog = view.labelView?.groupBy ? undefined : view.catalog;
  return (
    <>
      {disconnected ? (
        <Alert className="mx-3 my-1 w-auto px-2.5 py-2" role="status" variant="warning">
          <WifiOff aria-hidden="true" />
          <AlertDescription>
            {m.session_sidebar_cant_get_session_updates_right_now_the_sessions({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {!view.partitions && flatCatalog?.failed && flatCatalog.sessions.length === 0 ? (
        <Alert className="mx-3 my-1 w-auto px-2.5 py-2" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            {m.session_sidebar_couldnt_load_sessions_2({}, { locale })}
          </AlertDescription>
          <AlertActions>
            <Button size="xs" type="button" variant="secondary" onClick={flatCatalog.retry}>
              {m.session_sidebar_retry({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
      {view.layoutError ? (
        <Alert className="mx-3 my-1 w-auto px-2.5 py-2" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            {m.session_sidebar_couldnt_load_folders({}, { locale })}
          </AlertDescription>
          <AlertActions>
            <Button size="xs" type="button" variant="secondary" onClick={view.layoutError.retry}>
              {m.session_sidebar_retry({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
    </>
  );
}
