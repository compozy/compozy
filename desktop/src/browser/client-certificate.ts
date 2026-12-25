import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import type { App, Certificate, WebContents } from "electron";

import type { GuestPolicy } from "./browser-session";

function describe({ subjectName, issuerName, validExpiry }: Certificate) {
  const locale = getLocale();
  const date = new Date(validExpiry * 1000).toLocaleDateString(locale);
  return m.desktop_dialog_client_certificate_choice(
    { subject: subjectName, issuer: issuerName, date },
    { locale }
  );
}

/**
 * A client certificate names the operator, and Electron gives the first one of the system to each
 * site that asks. A page gets only the certificate that the operator selects, and nothing stores
 * the answer.
 */
export function askForClientCertificate(
  wc: WebContents,
  choose: GuestPolicy["choose"],
  permitted: () => boolean
): void {
  wc.on("select-client-certificate", (event, server, certificates, callback) => {
    event.preventDefault();
    // An answer without a certificate lets the site continue without one.
    const answer = callback as (certificate?: Certificate) => void;
    if (!permitted()) return answer();
    const question = m.desktop_dialog_client_certificate(
      { site: server.replace(/:443$/u, "") },
      { locale: getLocale() }
    );
    void choose(question, certificates.map(describe)).then(
      selected =>
        answer(selected !== undefined && permitted() ? certificates[selected] : undefined),
      () => answer()
    );
  });
}

/** Nobody can answer for contents that are not a page of the Browser, so they get no certificate. */
export function refuseClientCertificates(app: App): void {
  app.on("select-client-certificate", (event, _contents, _server, _certificates, callback) => {
    // The page already took the question.
    if (event.defaultPrevented) return;
    event.preventDefault();
    callback();
  });
}
