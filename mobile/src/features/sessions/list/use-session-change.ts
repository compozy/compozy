import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionsApi } from "@/data/sessions";

import { actionFailureReason } from "./session-action-failure";
import { reloadSessions } from "./session-verbs";

/** One change from a sheet, which stays open until the computer accepts it. */
export function useSessionChange(ref: SessionRef) {
  const { sessions: api } = useDataSource();
  const locale = useLocale();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<{ cause: unknown } | null>(null);
  const submit = async (call: (api: SessionsApi) => Promise<unknown>): Promise<boolean> => {
    setBusy(true);
    setFailure(null);
    try {
      await call(api);
    } catch (cause) {
      setBusy(false);
      setFailure({ cause });
      return false;
    }
    void reloadSessions(api, ref.computerId);
    return true;
  };
  const error = failure && actionFailureReason(failure.cause, locale);
  return { busy, error, submit };
}
