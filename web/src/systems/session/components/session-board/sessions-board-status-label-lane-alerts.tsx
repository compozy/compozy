import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { Ban, TriangleAlert } from "@compozy/ui/icons";
import { Alert, AlertDescription } from "@compozy/ui";

export function StatusLabelLaneAlerts({
  testId,
  deniedNames,
  uncountedNames,
  displayCount,
}: {
  testId: string;
  deniedNames: readonly string[];
  uncountedNames: readonly string[];
  displayCount: number | undefined;
}) {
  const locale = useLocale();

  return (
    <>
      {deniedNames.length > 0 ? (
        <Alert
          className="w-auto px-2.5 py-1.5"
          data-testid={`${testId}-denied`}
          role="status"
          variant="warning"
        >
          <Ban aria-hidden="true" />
          <AlertDescription>
            {m.session_board_access_denied_for({}, { locale })} {deniedNames.join(", ")}
            {m.session_board_its_sessions_are_hidden_from_this_lane({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {uncountedNames.length > 0 && displayCount !== undefined && displayCount > 0 ? (
        <Alert className="w-auto px-2.5 py-1.5" data-testid={`${testId}-uncounted`} role="status">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            {m.session_board_partial_counts_not_counted({}, { locale })} {uncountedNames.join(", ")}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}
