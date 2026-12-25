import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * The notice above Sources for each declared script that waits for the operator. It reads the
 * catalog, never the poll state: a new or paused source is never checked, so it would never ask.
 */
import { FileCode, SquareTerminal } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertMeta,
  AlertTitle,
  Button,
  Time,
} from "@compozy/ui";

import type { CheckInsEditorModel } from "../../hooks/use-check-ins-editor";
import { checkInScriptsAwaitingApproval } from "../../lib/agent-check-in-sources";
import type { AgentHeartbeatSourceCatalog } from "../../types";

type CatalogScript = AgentHeartbeatSourceCatalog["scripts"][number];

function waitingCopy(
  script: CatalogScript,
  paused: boolean,
  agentLabel: string,
  locale: Locale = getLocale()
) {
  if (script.approved_sha256) {
    return m.agent_editors_the_file_changed_since_you_approved_it_so({}, { locale });
  }
  if (paused) {
    return m.agent_editors_heartbeat_runs_it_on_this_computer_at_each(
      { agent_label: agentLabel },
      { locale }
    );
  }
  return m.agent_editors_heartbeat_runs_it_on_this_computer_at_each_check_in_it_stays(
    {},
    { locale }
  );
}

function ScriptApprovalNotice({
  script,
  model,
  agentLabel,
}: {
  script: CatalogScript;
  model: CheckInsEditorModel;
  agentLabel: string;
}) {
  const locale = useLocale();

  const { approve, approving, openScript } = model.sources;
  const busy = approving === script.name;
  const path = script.path;
  return (
    <Alert
      aria-label={m.agent_editors_name_needs_your_approval({ name: script.name }, { locale })}
      data-testid="check-in-script-approval"
      role="region"
    >
      <SquareTerminal aria-hidden="true" />
      <AlertTitle>
        {script.approved_sha256
          ? m.agent_editors_approve_the_new_version_of_name({ name: script.name }, { locale })
          : m.agent_editors_approve_name_to_let_it_run({ name: script.name }, { locale })}
      </AlertTitle>
      <AlertDescription>{waitingCopy(script, model.paused, agentLabel, locale)}</AlertDescription>
      <AlertMeta>
        {script.line_count ? (
          <span>
            {(script.line_count === 1
              ? m.agent_editors_lines_count_one
              : m.agent_editors_lines_count_many)(
              { count: script.line_count.toLocaleString(locale) },
              { locale }
            )}
          </span>
        ) : null}
        {script.last_modified ? (
          <span>
            {m.agent_editors_changed({}, { locale })}
            <Time iso={script.last_modified} />
          </span>
        ) : null}
      </AlertMeta>
      <AlertActions>
        {openScript && path ? (
          <Button onClick={() => openScript(path)} size="sm" type="button" variant="ghost">
            <FileCode aria-hidden="true" data-icon="inline-start" />
            {m.agent_editors_open_script({}, { locale })}
          </Button>
        ) : null}
        <Button
          aria-busy={busy || undefined}
          disabled={busy}
          onClick={() => approve(script.name, script.sha256)}
          size="sm"
          type="button"
        >
          {m.agent_editors_approve({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

/** One notice per declared script whose current bytes wait, in the file's order. */
export function CheckInScriptApprovals({
  model,
  agentLabel,
}: {
  model: CheckInsEditorModel;
  agentLabel: string;
}) {
  const { catalog, settings, readOnly } = model;
  if (readOnly || !catalog) return null;
  const waiting = checkInScriptsAwaitingApproval(settings.sources, catalog).flatMap(name => {
    const script = catalog.scripts.find(item => item.name === name);
    return script ? [script] : [];
  });
  if (waiting.length === 0) return null;
  return (
    <div className="flex flex-col gap-3">
      {waiting.map(script => (
        <ScriptApprovalNotice
          agentLabel={agentLabel}
          key={script.name}
          model={model}
          script={script}
        />
      ))}
    </div>
  );
}
