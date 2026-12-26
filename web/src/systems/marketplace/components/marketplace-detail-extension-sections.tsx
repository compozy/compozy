import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, Pill } from "@compozy/ui";

import { MarketplaceTrustWarningList } from "./marketplace-trust-warning-list";

function ExtensionEnvironmentState({
  required,
  typed = false,
  daemonOnly = [],
  missing,
  bound,
}: {
  required: string[];
  typed?: boolean;
  daemonOnly?: string[];
  missing: string[];
  bound: string[];
}) {
  const locale = useLocale();

  const boundValues = new Set(bound);
  const declaredValues = new Set(required);
  const stale = bound.filter(value => !declaredValues.has(value));
  if (!required.length && !stale.length)
    return (
      <p className="text-small-body text-muted-foreground">
        {m.marketplace_nothing_to_set_up({}, { locale })}
      </p>
    );
  const missingValues = new Set(missing);
  const daemonValues = new Set(daemonOnly);
  return (
    <div className="space-y-2" data-testid="extension-environment-state">
      {required.map(value => (
        <div className="flex items-center justify-between gap-3" key={value}>
          <code className="font-mono text-eyebrow text-fg">{value}</code>
          {boundValues.has(value) ? (
            <span className="text-form-label text-muted-foreground">
              {m.marketplace_set({}, { locale })}
            </span>
          ) : daemonValues.has(value) ? (
            <span className="text-form-label text-muted-foreground">
              {m.marketplace_uses_the_daemon_environment_the_extension_process_does({}, { locale })}
            </span>
          ) : missingValues.has(value) ? (
            <Pill form="plain" tone="warning">
              <Pill.Dot />
              {m.marketplace_missing({}, { locale })}
            </Pill>
          ) : (
            <span className="text-form-label text-muted-foreground">
              {typed
                ? m.marketplace_no_binding({}, { locale })
                : m.marketplace_from_your_system({}, { locale })}
            </span>
          )}
        </div>
      ))}
      {stale.map(value => (
        <div className="flex items-center justify-between gap-3" key={value}>
          <code className="font-mono text-eyebrow text-fg">{value}</code>
          <Pill form="plain" tone="warning">
            <Pill.Dot />
            {m.marketplace_set_no_longer_used({}, { locale })}
          </Pill>
        </div>
      ))}
    </div>
  );
}

function ExtensionDiagnostics({
  diagnostics,
  lastError,
}: {
  diagnostics: Array<{ id: string; title: string; message: string; severity: string }>;
  lastError?: string;
}) {
  const locale = useLocale();

  if (!diagnostics.length && !lastError) return null;
  return (
    <div className="flex flex-col gap-2">
      {lastError ? (
        <Alert data-testid="extension-last-error" role="note" variant="destructive">
          <CircleAlert aria-hidden="true" />
          <AlertTitle>{m.marketplace_last_error({}, { locale })}</AlertTitle>
          <AlertDescription>{lastError}</AlertDescription>
        </Alert>
      ) : null}
      <MarketplaceTrustWarningList items={diagnostics} />
    </div>
  );
}

export { ExtensionDiagnostics, ExtensionEnvironmentState };
