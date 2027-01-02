import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import type { AgentAvatarState } from "@compozy/ui";

import { useAgentSoul } from "../../hooks/use-agent-soul";
import { useUnsavedGuard } from "../../hooks/use-unsaved-guard";
import { useWhatItDoesEditor } from "../../hooks/use-what-it-does-editor";
import type { AgentPayload, AgentSoulPayload } from "../../types";
import { EditorLoadError, EditorLoading } from "./editor-states";
import { AgentWhatItDoesView } from "./what-it-does-view";

export interface AgentEditorProps {
  agent: AgentPayload;
  /** The selector agent reads send: a project id, `@user`, or `null`. */
  workspace: string | null;
  state: AgentAvatarState;
  /** An extension owns the definition, or the agent of this project moves or moved away. */
  readOnly: boolean;
  onAddToProject?: () => void;
  /** Opens a local file in the operator's editor; absent where the shell can't. */
  onOpenScript?: (path: string) => void;
}

function LoadedEditor({ payload, ...props }: AgentEditorProps & { payload: AgentSoulPayload }) {
  const locale = useLocale();

  const document = useWhatItDoesEditor(props.agent, props.workspace, payload);
  const guard = useUnsavedGuard({
    dirty: document.changes > 0,
    entityName: m.agent_editors_instructions({}, { locale }),
    onDiscard: document.discard,
    resourceKey: document.resourceKey,
    revision: document.revision,
  });
  return (
    <>
      <AgentWhatItDoesView
        agent={props.agent}
        document={document}
        readOnly={props.readOnly}
        state={props.state}
      />
      {guard.confirmDialog}
    </>
  );
}

export function AgentWhatItDoesEditor(props: AgentEditorProps) {
  const locale = useLocale();

  const soul = useAgentSoul(props.agent.name, props.workspace);
  if (soul.data) return <LoadedEditor {...props} payload={soul.data} />;
  if (soul.isError) {
    return (
      <EditorLoadError
        onRetry={() => void soul.refetch()}
        title={m.agent_editors_couldnt_load_this_page({}, { locale })}
      />
    );
  }
  return <EditorLoading label={m.agent_editors_loading_what_it_does({}, { locale })} />;
}
