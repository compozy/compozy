import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { Alert, Button } from "@compozy/ui";
import type { useSessionLabelPicker } from "../../hooks/use-session-label-picker";

export type SessionLabelPickerModel = ReturnType<typeof useSessionLabelPicker>;

export function SessionLabelPickerAlerts({ picker }: { picker: SessionLabelPickerModel }) {
  const locale = useLocale();

  return (
    <>
      {picker.applyFailure ? (
        <Alert
          data-testid="session-label-picker-failure"
          className="mx-2 mb-2 flex w-auto items-center gap-2 rounded-md border-0 p-2 text-eyebrow"
        >
          <span className="min-w-0 flex-1">{picker.applyFailure.message}</span>
          {picker.applyFailure.retryPatch ? (
            <Button
              size="sm"
              variant="outline"
              disabled={picker.mutations.isPending}
              onClick={() =>
                void picker.applySingleChange(
                  picker.applyFailure!.retryPatch!,
                  picker.applyFailure!.retryCatalogRevision,
                  { refetchBeforeApply: true }
                )
              }
            >
              {m.session_labels_retry({}, { locale })}
            </Button>
          ) : null}
        </Alert>
      ) : null}

      {picker.bulkFailures.length > 0 ? (
        <Alert
          data-testid="session-label-picker-bulk-failures"
          className="mx-2 mb-2 flex w-auto flex-col gap-2 rounded-md border-0 p-2.5 text-eyebrow"
        >
          <p className="font-medium text-fg">
            {m.session_labels_couldnt_update({}, { locale })} {picker.bulkFailures.length}{" "}
            {picker.bulkFailures.length === 1
              ? m.session_labels_session({}, { locale })
              : m.session_labels_sessions({}, { locale })}
            :
          </p>
          <ul className="space-y-1 text-subtle">
            {picker.bulkFailures.map(failure => (
              <li key={failure.sessionId} className="truncate">
                {failure.sessionTitle}: {failure.message}
              </li>
            ))}
          </ul>
          <div className="flex justify-end">
            <Button
              size="sm"
              variant="outline"
              disabled={picker.mutations.isPending}
              onClick={() =>
                void picker.handleApplyBulk(
                  picker.bulkFailures.map(f => f.sessionId),
                  picker.bulkRetryChanges
                )
              }
            >
              {m.session_labels_retry_failed({}, { locale })}
              {picker.bulkFailures.length})
            </Button>
          </div>
        </Alert>
      ) : null}
    </>
  );
}
