import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";

import { AccountApiError } from "../adapters/account-api-error";

export type AccountAccessError =
  | { kind: "progress"; code: string | undefined }
  | { kind: "start" | "signOut"; cause: unknown }
  | { kind: "unlink" };

export function accountAccessError(
  failure: AccountAccessError | null,
  locale: Locale
): string | null {
  if (!failure) return null;
  switch (failure.kind) {
    case "progress":
      if (failure.code === "account_login_expired")
        return m.account_sign_in_timed_out_try_again({}, { locale });
      return failure.code
        ? m.account_sign_in_did_not_complete_code({ code: failure.code }, { locale })
        : m.account_sign_in_did_not_complete({}, { locale });
    case "unlink":
      return m.account_signing_out_also_unlinks_this_computer_from_remote({}, { locale });
    case "start":
    case "signOut":
      if (failure.cause instanceof AccountApiError && failure.cause.code === "account_unavailable")
        return m.account_service_unavailable({}, { locale });
      if (failure.cause instanceof Error) return failure.cause.message;
      return failure.kind === "start"
        ? m.account_failed_to_start_sign_in_9({}, { locale })
        : m.account_failed_to_sign_out_9({}, { locale });
  }
}
