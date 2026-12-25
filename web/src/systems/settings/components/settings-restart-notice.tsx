import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, CheckCircle2 } from "@compozy/ui/icons";

import { RestartBanner, cn } from "@compozy/ui";

import {
  settingsRestartPresentation,
  type RuntimeRestartNoticeContext,
  type SettingsRestartViewState,
} from "../lib/restart-presentation";

type RestartState = SettingsRestartViewState;

/** Renders pending changes, runtime replacement, and restart progress. */
export function SettingsRestartNotice({
  className,
  restart,
  runtime,
  slug,
}: {
  className?: string;
  restart: RestartState;
  runtime?: RuntimeRestartNoticeContext;
  slug: string;
}) {
  const locale = useLocale();
  const presentation = settingsRestartPresentation(restart, runtime, locale);
  if (!presentation) return null;

  const description = presentation.sessionLabel ? (
    <>
      {presentation.body}
      <span className="mt-0.5 block text-form-hint text-subtle">{presentation.sessionLabel}</span>
    </>
  ) : (
    presentation.body
  );

  return (
    <RestartBanner
      actionLabel={presentation.triggerLabel}
      actionProps={{
        "data-testid": `settings-page-${slug}-restart-trigger`,
        variant: "neutral",
      }}
      busy={presentation.phase === "polling"}
      className={cn("rounded-md border-0 px-3.5 py-3 text-form-label md:px-3.5", className)}
      data-testid={`settings-page-${slug}-restart-notice`}
      description={description}
      dismissLabel={presentation.dismissLabel}
      dismissProps={{ "data-testid": `settings-page-${slug}-restart-dismiss` }}
      icon={presentation.phase === "successful" ? <CheckCircle2 /> : <AlertTriangle />}
      isPending={presentation.triggerPending}
      message={presentation.title}
      onDismiss={presentation.dismissLabel ? restart.dismiss : undefined}
      pendingLabel={presentation.triggerLabel}
      restartNow={presentation.triggerLabel ? () => restart.trigger() : undefined}
      tone={presentation.tone}
    />
  );
}
