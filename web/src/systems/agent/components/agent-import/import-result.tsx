/** Step 3: what the import did, and what the person must still do in the old app. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, AlertTitle } from "@compozy/ui";
import { CircleAlert } from "@compozy/ui/icons";

import { isSingular } from "@/lib/plural";

import type { AgentImportResult } from "../../types";

function FailedRoutines({ names }: { names: readonly string[] }) {
  const locale = useLocale();
  if (names.length === 0) return null;
  return (
    <Alert data-testid="agent-import-failed-routines" variant="warning">
      <CircleAlert aria-hidden="true" />
      <AlertTitle>{m.agent_import_routines_failed({}, { locale })}</AlertTitle>
      <AlertDescription>
        <ul className="list-disc ps-4">
          {[...new Set(names)].map(name => (
            <li className="wrap-anywhere" key={name}>
              {name}
            </li>
          ))}
        </ul>
        <p>{m.agent_import_routines_failed_help({}, { locale })}</p>
      </AlertDescription>
    </Alert>
  );
}

function PausedRoutines({ result }: { result: AgentImportResult }) {
  const locale = useLocale();
  const { paused_routines: paused } = result;
  if (paused === 0) return null;
  const count = paused.toLocaleString(locale);
  return (
    <div className="flex flex-col gap-1">
      <p className="text-body font-medium text-fg-strong">
        {isSingular(paused, locale)
          ? m.agent_import_paused_one({ count }, { locale })
          : m.agent_import_paused_many({ count }, { locale })}
      </p>
      {result.source_may_still_run ? (
        <p className="text-body text-pretty text-muted-foreground">
          {m.agent_import_old_app_runs({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}

export function ImportResult({ result }: { result: AgentImportResult }) {
  const locale = useLocale();
  return (
    <>
      <FailedRoutines names={result.failed_routines} />
      <PausedRoutines result={result} />
      <p className="text-body text-pretty text-muted-foreground">
        {m.agent_import_heartbeat_off({}, { locale })}
      </p>
      {result.catalog_pending ? (
        <p className="text-body text-pretty text-muted-foreground">
          {m.agent_import_catalog_pending({}, { locale })}
        </p>
      ) : null}
      {result.provenance_pending ? (
        <p className="text-body text-pretty text-muted-foreground">
          {m.agent_import_provenance_pending({}, { locale })}
        </p>
      ) : null}
    </>
  );
}
