import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S6: what a check-in may change on its own, and the actions a proposal can run as. */
import { Plus, Trash2, Wrench, Zap } from "@compozy/ui/icons";

import { Button, Disclosure, Field, FieldLabel, Input, Textarea } from "@compozy/ui";

import type { CheckInsEditorModel } from "../../hooks/use-check-ins-editor";
import {
  actionIdFor,
  checkInActionsProblem,
  type CheckInAction,
  type CheckInAuthorityForm,
} from "../../lib/agent-check-in-authority";
import { checkInToolTitle } from "../../lib/check-in-extension-labels";
import { SettingRow, ToggleRow } from "./rich-controls";

/** Writes the authority part of the form back into the document. */
function patchAuthority(model: CheckInsEditorModel) {
  const { document } = model;
  return (next: Partial<CheckInAuthorityForm>) =>
    document.setForm({
      ...document.form,
      authority: { ...document.form.authority, ...next },
    });
}

export function CheckInWrites({
  model,
  disabled,
}: {
  model: CheckInsEditorModel;
  disabled: boolean;
}) {
  const locale = useLocale();

  const patch = patchAuthority(model);
  const { writes } = model.settings.authority;
  const { writeTools, toolsState, writeWarnings } = model.authority;
  const known = new Set(writeTools.map(tool => tool.tool_id));
  const chosen = new Set(writes);
  const others: { id: string; label: string }[] = [];
  for (const id of writes) if (!known.has(id)) others.push({ id, label: id });
  // Selectors the list can't show, such as `mcp__server__*`, stay listed so a save keeps them.
  const rows = [
    ...writeTools.map(tool => {
      const title = checkInToolTitle(tool, locale);
      return { id: tool.tool_id, label: tool.server ? `${title} · ${tool.server}` : title };
    }),
    ...others,
  ];
  const toggle = (id: string, on: boolean) =>
    patch({ writes: on ? [...writes, id] : writes.filter(item => item !== id) });
  return (
    <SettingRow
      help={m.agent_editors_check_ins_run_unattended_only_these_tools_can({}, { locale })}
      helpLabel={m.agent_editors_about_what_it_can_change({}, { locale })}
      title={m.agent_editors_what_it_can_change({}, { locale })}
      value={writes.length === 0 ? m.agent_editors_nothing_reads_only({}, { locale }) : undefined}
    >
      {rows.length === 0 ? (
        <p className="text-small-body text-subtle">
          {toolsState === "loading"
            ? m.agent_editors_loading_its_tools({}, { locale })
            : toolsState === "error"
              ? m.agent_editors_couldnt_load_its_tools({}, { locale })
              : m.agent_editors_it_has_no_tools_that_change_things({}, { locale })}
        </p>
      ) : (
        <div className="flex flex-col divide-y divide-line-soft">
          {rows.map(row => (
            <ToggleRow
              checked={chosen.has(row.id)}
              disabled={disabled}
              icon={Wrench}
              key={row.id}
              label={row.label}
              onChange={on => toggle(row.id, on)}
            />
          ))}
        </div>
      )}
      {writeWarnings.map(warning => (
        <p className="text-small-body text-warning" key={warning} role="status">
          {warning}
        </p>
      ))}
    </SettingRow>
  );
}

function ActionEditor({
  action,
  disabled,
  onChange,
  onRemove,
}: {
  action: CheckInAction;
  disabled: boolean;
  onChange: (next: CheckInAction) => void;
  onRemove: () => void;
}) {
  const locale = useLocale();

  return (
    <div
      aria-label={action.title || m.agent_editors_new_action({}, { locale })}
      className="flex flex-col gap-3 rounded-lg bg-sunken p-4"
      role="group"
    >
      <Field>
        <FieldLabel htmlFor={`action-title-${action.id}`}>
          {m.agent_editors_title({}, { locale })}
        </FieldLabel>
        <Input
          disabled={disabled}
          id={`action-title-${action.id}`}
          onChange={event => onChange({ ...action, title: event.target.value })}
          placeholder={m.agent_editors_triage_new_issues({}, { locale })}
          value={action.title}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor={`action-instructions-${action.id}`}>
          {m.agent_editors_instructions({}, { locale })}
        </FieldLabel>
        <Textarea
          disabled={disabled}
          id={`action-instructions-${action.id}`}
          onChange={event => onChange({ ...action, instructions: event.target.value })}
          placeholder={m.agent_editors_label_each_new_issue_and_say_which_ones({}, { locale })}
          value={action.instructions}
        />
      </Field>
      <ToggleRow
        checked={action.autoAccept}
        disabled={disabled}
        help={m.agent_editors_runs_in_the_agents_main_session_with_its({}, { locale })}
        helpLabel={m.agent_editors_about_running_without_asking({}, { locale })}
        icon={Zap}
        label={m.agent_editors_do_it_without_asking_me({}, { locale })}
        onChange={autoAccept => onChange({ ...action, autoAccept })}
      />
      <Button
        className="self-start"
        disabled={disabled}
        onClick={onRemove}
        size="sm"
        type="button"
        variant="ghost"
      >
        <Trash2 aria-hidden="true" data-icon="inline-start" />
        {m.agent_editors_remove_action({}, { locale })}
      </Button>
    </div>
  );
}

export function CheckInActions({
  model,
  disabled,
}: {
  model: CheckInsEditorModel;
  disabled: boolean;
}) {
  const locale = useLocale();

  const patch = patchAuthority(model);
  const { actions } = model.settings.authority;
  const ids = actions.map(action => action.id);
  const problem = checkInActionsProblem(actions, locale);
  return (
    <SettingRow
      help={m.agent_editors_what_a_check_in_can_propose_doing_you({}, { locale })}
      helpLabel={m.agent_editors_about_check_in_actions({}, { locale })}
      title={m.agent_editors_actions({}, { locale })}
    >
      {actions.map((action, index) => (
        <ActionEditor
          action={action}
          disabled={disabled}
          key={action.id}
          onChange={next =>
            patch({ actions: actions.map((item, at) => (at === index ? next : item)) })
          }
          onRemove={() => patch({ actions: actions.filter((_, at) => at !== index) })}
        />
      ))}
      {problem && actions.length > 0 ? (
        <p className="text-small-body text-warning" role="status">
          {problem}
        </p>
      ) : null}
      <Button
        className="self-start"
        disabled={disabled}
        onClick={() =>
          patch({
            actions: [
              ...actions,
              { id: actionIdFor("action", ids), title: "", instructions: "", autoAccept: false },
            ],
          })
        }
        size="sm"
        type="button"
        variant="secondary"
      >
        <Plus aria-hidden="true" data-icon="inline-start" />
        {m.agent_editors_add_action({}, { locale })}
      </Button>
    </SettingRow>
  );
}

/**
 * Collapsible container for check-in write boundaries and auto-accept actions.
 * Collapsed by default for everyday agents with no custom writes or actions configured.
 */
export function CheckInAdvancedPermissions({
  model,
  disabled,
  defaultOpen,
}: {
  model: CheckInsEditorModel;
  disabled: boolean;
  defaultOpen?: boolean;
}) {
  const locale = useLocale();

  const { writes, actions } = model.settings.authority;
  const hasConfigured = writes.length > 0 || actions.length > 0;
  return (
    <Disclosure
      contentProps={{ className: "flex flex-col gap-6 p-4" }}
      data-testid="check-in-advanced-permissions"
      defaultOpen={defaultOpen ?? hasConfigured}
      label={m.agent_editors_advanced_permissions({}, { locale })}
      variant="framed"
    >
      <CheckInWrites disabled={disabled} model={model} />
      <CheckInActions disabled={disabled} model={model} />
    </Disclosure>
  );
}
