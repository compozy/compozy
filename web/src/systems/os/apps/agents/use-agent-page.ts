import {
  isAgentReadOnly,
  useAgentMovedPlace,
  useAgentProfile,
  useAgentWindowScope,
  type AgentPayload,
} from "@/systems/agent";

import { useOpenFileInEditor } from "../../hooks/use-open-file-in-editor";

function noPanel() {
  return undefined;
}

/** What a focused page of the agent reads and writes, in the project of the window. */
export function useAgentPage(agent: AgentPayload, active: boolean) {
  const { workspace } = useAgentWindowScope();
  const profile = useAgentProfile({
    agent,
    panel: null,
    setPanel: noPanel,
    active,
    memorySummary: "",
  });
  const moved = useAgentMovedPlace(agent, workspace);
  const onOpenScript = useOpenFileInEditor();
  return {
    profile,
    moved,
    editor: {
      agent,
      onAddToProject: profile.onOpenWhere,
      onOpenScript,
      readOnly: isAgentReadOnly(agent) || moved !== null,
      state: profile.state,
      workspace,
    },
  };
}
