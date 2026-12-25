import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Download, ExternalLink } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Checkbox, Pill, Spinner } from "@compozy/ui";
import {
  SettingsFieldRow,
  SettingsGroup,
  type SettingsObservabilitySection,
} from "@/systems/settings";
import { useSupportBundleDownload } from "@/systems/support";
import { formatBytes } from "./-observability-format";

type LogTailMeta = SettingsObservabilitySection["log_tail"];

function safeLogTailURL(value: string | undefined): string | null {
  if (!value || !URL.canParse(value, "http://localhost")) return null;
  const protocol = new URL(value, "http://localhost").protocol;
  return protocol === "http:" || protocol === "https:" ? value : null;
}

/** Diagnostics: two-step support-bundle consent + the live log stream row. */
export function ObservabilityDiagnosticsSection({ logTail }: { logTail: LogTailMeta }) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.web_routes_diagnostics({}, { locale })}>
      <SupportBundleRow />
      <LogTailRow logTail={logTail} />
    </SettingsGroup>
  );
}

const BUNDLE_STATUS_LABEL = (locale: Locale): Record<string, string> => ({
  get completed() {
    return m.web_routes_last_bundle_ready({}, { locale });
  },
  get failed() {
    return m.web_routes_last_bundle_failed({}, { locale });
  },
});

function SupportBundleRow() {
  const locale = useLocale();

  const supportBundle = useSupportBundleDownload();
  const [consentOpen, setConsentOpen] = useState(false);
  const [approved, setApproved] = useState(false);
  const [consentError, setConsentError] = useState<string | null>(null);
  const operation = supportBundle.operation;
  const errorMessage =
    consentError ??
    (supportBundle.error instanceof Error ? supportBundle.error.message : undefined);

  const closeConsent = () => {
    setConsentOpen(false);
    setApproved(false);
    setConsentError(null);
  };

  const handleCreate = async () => {
    if (!approved) {
      setConsentError(
        m.web_routes_approval_is_required_before_creating_a_support_bundle({}, { locale })
      );
      return;
    }
    setConsentError(null);
    try {
      await supportBundle.create({ includeStatus: true, yes: true });
      setConsentOpen(false);
      setApproved(false);
    } catch (error) {
      setConsentError(
        error instanceof Error
          ? error.message
          : m.web_routes_support_bundle_creation_failed_try_again({}, { locale })
      );
    }
  };

  return (
    <div className="flex flex-col" data-testid="settings-page-observability-support-bundle">
      <SettingsFieldRow
        label={m.web_routes_support_bundle({}, { locale })}
        help={m.web_routes_a_privacy_safe_bundle_to_share_with_support({}, { locale })}
        description={
          operation ? (
            <span
              className="text-form-hint text-subtle"
              data-testid="settings-page-observability-support-bundle-status"
              title={operation.status}
            >
              {BUNDLE_STATUS_LABEL(locale)[operation.status] ??
                m.web_routes_preparing_bundle({}, { locale })}
            </span>
          ) : undefined
        }
        control={
          consentOpen ? null : (
            <Button
              data-testid="settings-page-observability-support-bundle-button"
              disabled={supportBundle.isPending}
              onClick={() => setConsentOpen(true)}
              size="sm"
              type="button"
              variant="neutral"
            >
              {m.web_routes_create_bundle({}, { locale })}
            </Button>
          )
        }
      />
      {consentOpen ? (
        <div
          className="mx-4 mb-3 flex flex-col gap-3 rounded-lg bg-sunken px-4 py-3"
          data-testid="settings-page-observability-support-bundle-consent-panel"
        >
          <label className="flex items-start gap-3 text-small-body text-fg">
            <Checkbox
              checked={approved}
              className="mt-0.5"
              data-testid="settings-page-observability-support-bundle-consent"
              onCheckedChange={checked => {
                setApproved(checked);
                if (checked) setConsentError(null);
              }}
            />
            <span>
              {m.web_routes_i_approve_creating_a_privacy_safe_support_bundle({}, { locale })}
            </span>
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              data-testid="settings-page-observability-support-bundle-create"
              disabled={supportBundle.isPending || !approved}
              onClick={() => void handleCreate()}
              size="sm"
              type="button"
            >
              {supportBundle.isPending ? (
                <Spinner className="size-3.5" />
              ) : (
                <Download className="size-3.5" />
              )}
              {supportBundle.isPending
                ? m.web_routes_preparing({}, { locale })
                : m.web_routes_create_download({}, { locale })}
            </Button>
            <Button
              data-testid="settings-page-observability-support-bundle-cancel"
              disabled={supportBundle.isPending}
              onClick={closeConsent}
              size="sm"
              type="button"
              variant="ghost"
            >
              {m.web_routes_cancel({}, { locale })}
            </Button>
          </div>
          {operation?.size_bytes ? (
            <span
              className="text-form-hint text-muted-foreground"
              data-testid="settings-page-observability-support-size"
            >
              {m.web_routes_size({}, { locale })}
              {formatBytes(operation.size_bytes)}
            </span>
          ) : null}
          {errorMessage ? (
            <p
              className="text-small-body wrap-anywhere text-destructive"
              data-testid="settings-page-observability-support-bundle-error"
              role="alert"
            >
              {errorMessage}
            </p>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

function LogTailRow({ logTail }: { logTail: LogTailMeta }) {
  const locale = useLocale();

  const streamURL = safeLogTailURL(logTail.stream_url);
  return (
    <SettingsFieldRow
      data-testid="settings-page-observability-log-tail"
      label={m.web_routes_live_logs({}, { locale })}
      description={
        <Pill
          data-testid="settings-page-observability-log-tail-transport"
          form="plain"
          title={
            logTail.transport
              ? m.web_routes_transport_transport({ transport: logTail.transport }, { locale })
              : undefined
          }
          tone={logTail.available ? "success" : "neutral"}
        >
          <Pill.Dot />
          {logTail.available
            ? m.web_routes_available({}, { locale })
            : m.web_routes_unavailable({}, { locale })}
        </Pill>
      }
      control={
        logTail.available && streamURL ? (
          <a
            className="inline-flex items-center gap-1.5 text-small-body text-fg transition-colors duration-base hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
            data-testid="settings-page-observability-log-tail-link"
            href={streamURL}
            rel="noreferrer"
            target="_blank"
          >
            <ExternalLink className="size-3.5" />
            {m.web_routes_open_stream({}, { locale })}
          </a>
        ) : null
      }
    />
  );
}
