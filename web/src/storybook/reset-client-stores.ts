import { resetSettingsRestartStore } from "@/systems/settings/stores/use-settings-restart-store";
import { sessionQuestionnaireStore } from "@/systems/session/stores/session-questionnaire-store";
import { sessionStore } from "@/systems/session/stores/session-store";
import { clearActiveWorkspaceSelection } from "@/systems/workspace/stores/active-workspace-store";

/**
 * Resets the module-level client stores views read outside React state (workspace selection,
 * session drafts, questionnaire drafts, pending settings restart), so a story or prototype canvas never inherits the
 * previous one's edits. Storybook and the prototype gallery share it.
 */
export function resetClientStores() {
  clearActiveWorkspaceSelection();
  sessionStore.trigger.allDraftsDiscarded();
  sessionQuestionnaireStore.trigger.reset();
  resetSettingsRestartStore();
}
