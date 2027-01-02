/** Step 2: what enters and what stays out. Nothing is written yet. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, AlertTitle, Empty, Panel, Section } from "@compozy/ui";
import { Check, CircleAlert } from "@compozy/ui/icons";

import type { AgentImportModel } from "../../hooks/use-agent-import";
import { importProductName, type AgentImportDraft } from "../../lib/agent-import";
import type { AgentImportItem } from "../../types";
import { ImportIssue } from "./import-issue";
import { ImportItemRow } from "./import-item-row";

function ImportItems({
  label,
  note,
  items,
  model,
}: {
  label: string;
  note: string;
  items: readonly AgentImportItem[];
  model: AgentImportModel;
}) {
  if (items.length === 0) return null;
  return (
    <Section label={label} note={note}>
      <Panel bodyClassName="p-0" className="overflow-hidden">
        <ul aria-label={label} className="divide-y divide-line-soft">
          {items.map(item => (
            <ImportItemRow
              chosen={model.isChosen(item)}
              disabled={model.applying}
              item={item}
              key={item.id}
              onChoose={chosen => model.choose(item.id, chosen)}
            />
          ))}
        </ul>
      </Panel>
    </Section>
  );
}

export function ImportPreview({
  draft,
  model,
}: {
  draft: AgentImportDraft;
  model: AgentImportModel;
}) {
  const locale = useLocale();
  const { plan, sourceId } = draft;
  // A new preview that failed is newer than the import that asked for it.
  const issue = model.planIssue ?? model.applyIssue;
  const step = model.planIssue ? "plan" : "apply";
  // A row keeps its list when the person changes it, so the list does not move under the pointer.
  const enters = plan.items.filter(item => item.selected);
  const staysOut = plan.items.filter(item => !item.selected);
  return (
    <>
      {draft.changed ? (
        <Alert data-testid="agent-import-changed" variant="warning">
          <CircleAlert aria-hidden="true" />
          <AlertTitle>{m.agent_import_changed({}, { locale })}</AlertTitle>
          <AlertDescription>{m.agent_import_changed_help({}, { locale })}</AlertDescription>
        </Alert>
      ) : null}
      <ImportIssue
        busy={model.planningId !== null}
        issue={issue}
        onName={name => model.preview(sourceId, name)}
        onRetry={
          step === "apply" && issue === "refused"
            ? undefined
            : () => model.preview(sourceId, plan.agent)
        }
        step={step}
        suggestion={`${plan.source.name} ${importProductName(plan.source.product)}`}
      />
      {plan.items.length === 0 ? (
        <Empty icon={Check} title={m.agent_import_nothing_new({}, { locale })} />
      ) : null}
      <ImportItems
        items={enters}
        label={m.agent_import_enters({}, { locale })}
        model={model}
        note={m.agent_import_enters_help({}, { locale })}
      />
      <ImportItems
        items={staysOut}
        label={m.agent_import_stays_out({}, { locale })}
        model={model}
        note={m.agent_import_stays_out_help({}, { locale })}
      />
    </>
  );
}
