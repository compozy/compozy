import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import { actionFailureReason } from "./session-action-failure";
import { changedTo } from "./session-row-changes";
import { settleSessions } from "./session-verbs";

/**
 * One change from a sheet, which stays open until the computer accepts it. The call answers with the
 * values that the list shows from then on.
 */
export function useSessionChange(ref: SessionRef) {
  const { sessions: api } = useDataSource();
  const locale = useLocale();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<{ cause: unknown } | null>(null);
  const submit = async (
    call: (api: SessionsApi) => Promise<Partial<SessionSummary>>
  ): Promise<boolean> => {
    setBusy(true);
    setFailure(null);
    let values: Partial<SessionSummary>;
    try {
      values = await call(api);
    } catch (cause) {
      setBusy(false);
      setFailure({ cause });
      return false;
    }
    void settleSessions(api, [ref], changedTo(values));
    return true;
  };
  const error = failure && actionFailureReason(failure.cause, locale);
  return { busy, error, submit };
}
