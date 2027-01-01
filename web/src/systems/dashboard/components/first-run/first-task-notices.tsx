import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { Info, RefreshCw, RotateCcw, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  buttonVariants,
} from "@compozy/ui";

import type { FirstTaskPreviewModel } from "../../hooks/use-first-run";
import { firstTaskEndedCopy } from "../../lib/first-run-copy";

interface FirstTaskNoticesProps {
  preview: FirstTaskPreviewModel;
  onCheckAgain: () => void;
  onProvider: (provider: string) => void;
}

/** Everything that the person must know before the next run, the most recent event first. */
export function FirstTaskNotices({ preview, onCheckAgain, onProvider }: FirstTaskNoticesProps) {
  return (
    <>
      {preview.startError ? <StartFailed message={preview.startError} /> : null}
      {preview.changed ? <PreviewChanged /> : null}
      <EndedRun preview={preview} />
      <ProviderNotice onProvider={onProvider} preview={preview} />
      <TaskNotice onCheckAgain={onCheckAgain} preview={preview} />
    </>
  );
}

function StartFailed({ message }: { message: string }) {
  const locale = useLocale();
  return (
    <Alert variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertTitle>{m.dashboard_first_failed_to_start({}, { locale })}</AlertTitle>
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  );
}

function PreviewChanged() {
  const locale = useLocale();
  return (
    <Alert variant="neutral">
      <RefreshCw aria-hidden="true" />
      <AlertTitle>{m.dashboard_first_changed({}, { locale })}</AlertTitle>
      <AlertDescription>{m.dashboard_first_changed_detail({}, { locale })}</AlertDescription>
    </Alert>
  );
}

function EndedRun({ preview: { ended } }: { preview: FirstTaskPreviewModel }) {
  const locale = useLocale();
  if (!ended) return null;
  const copy = firstTaskEndedCopy(ended, locale);
  const failed = ended.state === "failed";
  const Icon = failed ? TriangleAlert : RotateCcw;
  return (
    <Alert variant={failed ? "warning" : "neutral"}>
      <Icon aria-hidden="true" />
      <AlertTitle>{copy.title}</AlertTitle>
      <AlertDescription>{copy.detail}</AlertDescription>
    </Alert>
  );
}

function ProviderSettingsLink() {
  const locale = useLocale();
  return (
    <Link className={buttonVariants({ size: "xs", variant: "secondary" })} to="/settings/providers">
      {m.dashboard_first_provider_settings({}, { locale })}
    </Link>
  );
}

function ProviderNotice({
  preview: { alternates, catalog, provider },
  onProvider,
}: {
  preview: FirstTaskPreviewModel;
  onProvider: (provider: string) => void;
}) {
  const locale = useLocale();
  if (!catalog.read_only_supported) {
    return (
      <Alert variant="warning">
        <TriangleAlert aria-hidden="true" />
        <AlertTitle>
          {m.dashboard_first_no_read_only({ provider: provider.name }, { locale })}
        </AlertTitle>
        <AlertDescription>
          {alternates.length > 0
            ? m.dashboard_first_no_read_only_choose({}, { locale })
            : m.dashboard_first_no_read_only_add({}, { locale })}
        </AlertDescription>
        <AlertActions>
          {alternates.length > 0 ? (
            alternates.map(alternate => (
              <Button
                key={alternate.id}
                onClick={() => onProvider(alternate.id)}
                size="xs"
                type="button"
                variant="secondary"
              >
                {m.dashboard_first_use_provider({ provider: alternate.name }, { locale })}
              </Button>
            ))
          ) : (
            <ProviderSettingsLink />
          )}
        </AlertActions>
      </Alert>
    );
  }
  if (!provider.signedOut) return null;
  return (
    <Alert variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertTitle>
        {m.dashboard_first_signed_out({ provider: provider.name }, { locale })}
      </AlertTitle>
      <AlertDescription>{m.dashboard_first_signed_out_detail({}, { locale })}</AlertDescription>
      <AlertActions>
        <ProviderSettingsLink />
      </AlertActions>
    </Alert>
  );
}

/** What the daemon says about the files of this task. Without a preview the task cannot start. */
function TaskNotice({
  preview: { busy, option },
  onCheckAgain,
}: {
  preview: FirstTaskPreviewModel;
  onCheckAgain: () => void;
}) {
  const locale = useLocale();
  if (option.preview_id === "") {
    return (
      <Alert variant="neutral">
        <Info aria-hidden="true" />
        <AlertTitle>{m.dashboard_first_unavailable({}, { locale })}</AlertTitle>
        {option.notice ? <AlertDescription>{option.notice}</AlertDescription> : null}
        <AlertActions>
          <Button
            disabled={busy}
            onClick={onCheckAgain}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.dashboard_first_check_again({}, { locale })}
          </Button>
        </AlertActions>
      </Alert>
    );
  }
  return option.notice ? (
    <p className="text-small-body text-pretty text-muted-foreground">{option.notice}</p>
  ) : null;
}
