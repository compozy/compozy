import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { useActiveWorkspace } from "@/systems/workspace";

import { useAgentMemory } from "../../hooks/use-agent-memory";
import { useMemoryEditor } from "../../hooks/use-memory-editor";
import { useUnsavedGuard } from "../../hooks/use-unsaved-guard";
import { agentScopeLabel } from "../../lib/agent-instance";
import type { AgentMemoryDocument } from "../../types";
import type { AgentEditorProps } from "./agent-what-it-does-editor";
import { EditorLoadError, EditorLoading } from "./editor-states";
import { AgentMemoryView } from "./memory-view";

interface AgentMemoryEditorProps extends AgentEditorProps {
  /** The agent of this project moves or moved away, so a new note would not reach it. */
  locked?: boolean;
}

function LoadedEditor({
  payload,
  ...props
}: AgentMemoryEditorProps & { payload: AgentMemoryDocument }) {
  const locale = useLocale();

  const model = useMemoryEditor(props.agent, props.workspace, payload, props.locked);
  const guard = useUnsavedGuard({
    dirty: model.document.changes > 0,
    entityName: m.agent_editors_memory({}, { locale }),
    onDiscard: model.document.discard,
    resourceKey: model.document.resourceKey,
    revision: model.document.revision,
  });
  const { workspaces } = useActiveWorkspace();
  const scopeLabel = (scope: string) =>
    workspaces.find(item => item.id === scope)?.name ?? agentScopeLabel(scope, locale);
  return (
    <>
      <AgentMemoryView
        agent={props.agent}
        model={model}
        scopeLabel={scopeLabel}
        state={props.state}
      />
      {guard.confirmDialog}
    </>
  );
}

/** Memory stays editable when an extension owns the definition: the notes are the operator's. */
export function AgentMemoryEditor(props: AgentMemoryEditorProps) {
  const locale = useLocale();

  const memory = useAgentMemory(props.agent.name, props.workspace);
  if (memory.data) return <LoadedEditor {...props} payload={memory.data} />;
  if (memory.isError) {
    return (
      <EditorLoadError
        onRetry={() => void memory.refetch()}
        title={m.agent_editors_couldnt_load_this_page({}, { locale })}
      />
    );
  }
  return <EditorLoading label={m.agent_editors_loading_memory({}, { locale })} />;
}
