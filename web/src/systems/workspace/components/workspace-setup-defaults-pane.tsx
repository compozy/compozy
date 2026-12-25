import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  CommandSelectChip,
  CommandSelectChipStrip,
  Field,
  FieldHeader,
  FieldLabel,
  FormSection,
  HelpTip,
  Input,
  isImeKey,
  Skeleton,
  SkeletonRegion,
} from "@compozy/ui";

import type { WorkspaceSetupContent } from "../hooks/use-workspace-setup-content";
import type {
  WorkspaceSetupCollection,
  WorkspaceSetupDefaultsModel,
} from "../lib/workspace-setup-defaults";
import { AgentCommandSelect } from "@/systems/agent";

interface WorkspaceSetupDefaultsPaneProps {
  setup: WorkspaceSetupContent;
  defaults: WorkspaceSetupDefaultsModel;
}

function agentPlaceholder(
  state: WorkspaceSetupCollection<unknown>["state"],
  count: number,
  locale: Locale = getLocale()
) {
  if (state === "error") return m.workspace_agents_unavailable({}, { locale });
  return count === 0
    ? m.workspace_no_agents_available({}, { locale })
    : m.workspace_no_default_agent({}, { locale });
}

function CollectionStateMessage<T>({
  collection,
  error,
  testId,
}: {
  collection: WorkspaceSetupCollection<T>;
  error: string;
  testId: string;
}) {
  if (collection.state === "error") {
    return (
      <p className="text-form-hint text-destructive" data-testid={`${testId}-error`} role="alert">
        {error}: {collection.message}
      </p>
    );
  }

  return null;
}

/**
 * Right pane of the split shell: the session defaults carried by
 * `CreateWorkspaceRequest`. Every field here is optional and editable later.
 */
export function WorkspaceSetupDefaultsPane({ setup, defaults }: WorkspaceSetupDefaultsPaneProps) {
  const locale = useLocale();

  const [pendingDir, setPendingDir] = useState("");
  const disabled = setup.submissionMode !== null;
  const agents = defaults.agents.state === "ready" ? defaults.agents.entries : [];
  const agentsUnavailable = defaults.agents.state !== "ready";

  const commitDir = () => {
    setup.addDir(pendingDir);
    setPendingDir("");
  };

  return (
    <FormSection title={m.workspace_defaults_for_new_sessions({}, { locale })}>
      <div className="flex flex-col gap-4">
        <Field>
          <FieldLabel htmlFor="workspace-setup-default-agent">
            {m.workspace_default_agent({}, { locale })}
          </FieldLabel>
          {defaults.agents.state === "loading" ? (
            <SkeletonRegion
              data-testid="workspace-setup-default-agent-loading"
              label={m.workspace_loading_agents({}, { locale })}
            >
              <Skeleton className="h-input w-full rounded-md" />
            </SkeletonRegion>
          ) : (
            <AgentCommandSelect
              agents={agents}
              clearLabel={m.workspace_no_default_agent({}, { locale })}
              disabled={disabled || agentsUnavailable}
              fieldLabel={m.workspace_default_agent({}, { locale })}
              onChange={next => setup.setDefaultAgent(next ?? "")}
              placeholder={agentPlaceholder(defaults.agents.state, agents.length, locale)}
              triggerId="workspace-setup-default-agent"
              triggerTestId="workspace-setup-default-agent-select"
              value={setup.draft.defaultAgent || null}
            />
          )}
          <CollectionStateMessage
            collection={defaults.agents}
            error={m.workspace_could_not_load_agents({}, { locale })}
            testId="workspace-setup-default-agent"
          />
        </Field>

        <Field>
          <FieldHeader>
            <FieldLabel htmlFor="workspace-setup-add-dir">
              {m.workspace_other_folders_agents_can_read({}, { locale })}
            </FieldLabel>
            <HelpTip label={m.workspace_about_other_folders({}, { locale })}>
              {m.workspace_sessions_in_this_project_can_also_read_these({}, { locale })}
            </HelpTip>
          </FieldHeader>
          <div className="flex items-center gap-2">
            <Input
              className="font-mono"
              data-testid="workspace-setup-add-dir-input"
              disabled={disabled}
              id="workspace-setup-add-dir"
              onChange={event => setPendingDir(event.target.value)}
              onKeyDown={event => {
                if (event.key !== "Enter" || isImeKey(event)) return;
                // The pane lives inside the dialog form; Enter adds a chip here
                // rather than submitting the workspace.
                event.preventDefault();
                commitDir();
              }}
              placeholder="/Users/you/Dev/shared-libs"
              value={pendingDir}
            />
            <Button
              data-testid="workspace-setup-add-dir-submit"
              disabled={disabled || pendingDir.trim() === ""}
              onClick={commitDir}
              size="sm"
              type="button"
              variant="secondary"
            >
              <Plus className="size-3.5" />
              {m.workspace_add({}, { locale })}
            </Button>
          </div>
          {setup.draft.addDirs.length > 0 ? (
            <CommandSelectChipStrip className="mt-2" data-testid="workspace-setup-add-dir-list">
              {setup.draft.addDirs.map(dir => (
                <CommandSelectChip
                  aria-label={m.workspace_remove_dir({ dir }, { locale })}
                  disabled={disabled}
                  key={dir}
                  onRemove={() => setup.removeDir(dir)}
                >
                  {dir}
                </CommandSelectChip>
              ))}
            </CommandSelectChipStrip>
          ) : null}
        </Field>
      </div>
    </FormSection>
  );
}
