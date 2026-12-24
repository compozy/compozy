import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope, BrowserTab } from "../types";

/** The decision of the operator about the certificate on screen. The daemon then loads the page. */
export function useBrowserCertificateTrust(scope: BrowserScope, tab: BrowserTab) {
  const locale = useLocale();

  const client = useQueryClient();
  const challenge = tab.load_error?.certificate?.challenge_id;
  const decision = useMutation({
    mutationFn: (id: string) => browserApi.trustCertificate(scope, tab.tab_id, id),
    // A refused decision also reads the page again, because the page can have a new certificate.
    onSettled: () => client.invalidateQueries({ queryKey: browserKeys.tab(scope, tab.tab_id) }),
  });
  const { error } = decision;
  const stale = error instanceof BrowserApiError && error.code === "browser_control_lost";
  return {
    trust: challenge ? () => decision.mutate(challenge) : undefined,
    // The page can load a moment after the answer. One challenge takes one decision.
    pending: decision.isPending || (decision.isSuccess && decision.variables === challenge),
    error: stale
      ? m.browser_the_page_changed_review_its_certificate_again({}, { locale })
      : error?.message,
  };
}
