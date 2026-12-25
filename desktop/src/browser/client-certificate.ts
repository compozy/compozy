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
  // A page can open more than one connection to a server before the answer. One question covers them.
  const waiting = new Map<string, Promise<string | undefined>>();
  const ask = (server: string, certificates: readonly Certificate[]) => {
    const known = waiting.get(server);
    if (known) return known;
    const question = m.desktop_dialog_client_certificate(
      { site: server.replace(/:443$/u, "") },
      { locale: getLocale() }
    );
    const selection = choose(question, certificates.map(describe))
      .then(selected => (selected === undefined ? undefined : certificates[selected]?.data))
      .finally(() => waiting.delete(server));
    waiting.set(server, selection);
    return selection;
  };
  wc.on("select-client-certificate", (event, server, certificates, callback) => {
    event.preventDefault();
    // An answer without a certificate lets the site continue without one.
    const answer = callback as (certificate?: Certificate) => void;
    if (!permitted()) return answer();
    void ask(server, certificates).then(
      data =>
        answer(
          data !== undefined && permitted()
            ? certificates.find(certificate => certificate.data === data)
            : undefined
        ),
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
