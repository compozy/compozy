import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { useAgentHeartbeat } from "../../hooks/use-agent-heartbeat";
import { useCheckInsEditor } from "../../hooks/use-check-ins-editor";
import { useUnsavedGuard } from "../../hooks/use-unsaved-guard";
import type { AgentHeartbeatPayload } from "../../types";
import type { AgentEditorProps } from "./agent-what-it-does-editor";
import { AgentCheckInsView } from "./check-ins-view";
import { EditorLoadError, EditorLoading } from "./editor-states";

function LoadedEditor({
  payload,
  ...props
}: AgentEditorProps & { payload: AgentHeartbeatPayload }) {
  const locale = useLocale();

  const model = useCheckInsEditor(
    props.agent,
    props.workspace,
    payload,
    props.readOnly,
    props.onOpenScript
  );
  const guard = useUnsavedGuard({
    dirty: model.document.changes > 0,
    entityName: m.agent_editors_heartbeat({}, { locale }),
    onDiscard: model.document.discard,
    resourceKey: model.document.resourceKey,
    revision: model.document.revision,
  });
  return (
    <>
      <AgentCheckInsView
        agent={props.agent}
        model={model}
        onAddToProject={props.onAddToProject}
        state={props.state}
      />
      {guard.confirmDialog}
    </>
  );
}

export function AgentCheckInsEditor(props: AgentEditorProps) {
  const locale = useLocale();

  const heartbeat = useAgentHeartbeat(props.agent.name, props.workspace);
  if (heartbeat.data) return <LoadedEditor {...props} payload={heartbeat.data} />;
  if (heartbeat.isError) {
    return (
      <EditorLoadError
        onRetry={() => void heartbeat.refetch()}
        title={m.agent_editors_couldnt_load_this_page({}, { locale })}
      />
    );
  }
  return <EditorLoading label={m.agent_editors_loading_heartbeat({}, { locale })} />;
}
