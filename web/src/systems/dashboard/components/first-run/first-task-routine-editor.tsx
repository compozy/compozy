import { useNavigate } from "@tanstack/react-router";
import { useEffect, useEffectEvent } from "react";

import {
  AutomationEditorDialog,
  useAutomationEditor,
  type AutomationSuggestion,
} from "@/systems/automation";
import { useActiveWorkspace } from "@/systems/workspace";

/** The present suggestion editor with the routine of a first task. It opens when it mounts. */
export function FirstTaskRoutineEditor({
  onSaved,
  suggestion,
}: {
  onSaved: () => void;
  suggestion: AutomationSuggestion;
}) {
  const navigate = useNavigate();
  const { registeredWorkspaces } = useActiveWorkspace();
  const editor = useAutomationEditor({
    activeWorkspaceId: suggestion.workspace_id,
    workspaces: registeredWorkspaces,
    onSaved: saved => {
      onSaved();
      void navigate({ to: "/automations/jobs/$jobId", params: { jobId: saved.automation.id } });
    },
  });
  const open = useEffectEvent(() => editor.openSuggestion(suggestion));
  useEffect(() => open(), []);
  return <AutomationEditorDialog {...editor.editorDialogProps} />;
}
