import { getLocale } from "@compozy/i18n";
import { Alert } from "react-native";

import type { SessionRef, SessionsApi } from "@/data/sessions";

import { sessionNoticeStoreFor } from "../list/session-notice-store";
import { reloadSessions } from "../list/session-verbs";
import { newSessionErrorText, type NewSessionError } from "./start-session";

/** A start that ended well after its sheet closed. The open screen stays. */
export function offerStartedSession(api: SessionsApi, ref: SessionRef, onOpen: () => void): void {
  void reloadSessions(api, ref.computerId);
  sessionNoticeStoreFor(api).show({ kind: "started", onOpen });
}

/** A start that failed after its sheet closed. The next sheet has the text. */
export function reportFailedStart(error: NewSessionError): void {
  const { title, detail } = newSessionErrorText(error, getLocale());
  Alert.alert(title, detail ?? undefined);
}
