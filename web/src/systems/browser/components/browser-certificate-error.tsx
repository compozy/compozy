import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Empty, MetadataList, MetadataListRow } from "@compozy/ui";
import { ShieldAlert } from "@compozy/ui/icons";
import type { BrowserCertificate } from "../types";

export interface BrowserCertificateErrorProps {
  /** An older daemon or desktop app tells only the error code. */
  certificate?: BrowserCertificate | null;
  /** Absent for a viewer that cannot decide. */
  onTrust?: () => void;
  onBack?: () => void;
  /** Opens a page that streams on this computer, which can trust each site. */
  onThisComputer?: () => void;
  pending?: boolean;
  /** Why the last decision had no effect. */
  error?: string;
}

/** The page area when the certificate of a site is not trusted. */
export function BrowserCertificateError({
  code,
  reason,
  certificate,
  onTrust,
  onBack,
  onThisComputer,
  pending,
  error,
}: BrowserCertificateErrorProps & { code: string; reason: string }) {
  const locale = useLocale();

  const trust = certificate?.trustable ? onTrust : undefined;
  const elsewhere = certificate?.trustable ? undefined : onThisComputer;
  return (
    <Empty
      className="size-full overflow-y-auto rounded-none bg-canvas px-6"
      titleAs="h2"
      icon={<ShieldAlert className="size-5 text-attn" />}
      title={m.browser_this_certificate_is_not_trusted({}, { locale })}
      description={reason}
      hint={code}
      action={
        certificate || trust || elsewhere || onBack ? (
          <div className="flex w-full max-w-md flex-col items-center gap-4">
            {certificate && <CertificateDetails certificate={certificate} />}
            {error && (
              <p role="alert" className="text-small-body text-destructive">
                {error}
              </p>
            )}
            <div className="flex flex-wrap items-center justify-center gap-2">
              {trust && (
                <Button disabled={pending} onClick={trust}>
                  {m.browser_trust_and_open({}, { locale })}
                </Button>
              )}
              {elsewhere && (
                <Button disabled={pending} onClick={elsewhere}>
                  {m.browser_open_on_this_computer({}, { locale })}
                </Button>
              )}
              {onBack && (
                <Button variant="ghost" disabled={pending} onClick={onBack}>
                  {m.browser_go_back({}, { locale })}
                </Button>
              )}
            </div>
          </div>
        ) : undefined
      }
    />
  );
}

function CertificateDetails({ certificate }: { certificate: BrowserCertificate }) {
  const locale = useLocale();

  const expires = new Date(certificate.expires_at);
  return (
    <MetadataList className="w-full text-start">
      <MetadataListRow label={m.browser_site({}, { locale })}>
        {certificate.subject}
      </MetadataListRow>
      <MetadataListRow label={m.browser_issuer({}, { locale })}>
        {certificate.issuer}
      </MetadataListRow>
      <MetadataListRow label={m.browser_expires({}, { locale })}>
        <time dateTime={certificate.expires_at}>
          {expires.toLocaleDateString(locale, { dateStyle: "medium" })}
        </time>
      </MetadataListRow>
      <MetadataListRow
        label={m.browser_fingerprint({}, { locale })}
        valueProps={{ className: "font-mono text-badge" }}
      >
        {certificate.fingerprint}
      </MetadataListRow>
    </MetadataList>
  );
}
