/** A question and an approval of two members. Their sessions hold them, so they are not in the run. */
import { useSessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import { PermissionDockView } from "@/systems/session/components/permission-dock-view";
import { SessionQuestionnaireDockView } from "@/systems/session/components/session-questionnaire-dock";
import { questionnaireFromPending } from "@/systems/session/lib/session-questionnaire";
import { questionnairePendingFixture } from "@/systems/session/mocks/session-questionnaire-fixtures";

const ignore = () => undefined;

const SIGN_IN = questionnaireFromPending(
  questionnairePendingFixture({
    requestId: "ask-sign-in",
    questions: [
      {
        question: "Should a page stay signed in when you move it to another window?",
        description: "The page keeps its sign-in only when both windows share one browser profile.",
        choices: ["Yes, share one profile", "No, keep windows separate"],
        choice_descriptions: [
          "You sign in once. Every window sees the same accounts.",
          "You can use two accounts at once, but you sign in again.",
        ],
        recommended: 0,
      },
    ],
  })
);

export function QuestionControl() {
  const model = useSessionQuestionnaireModel({
    questionnaire: SIGN_IN,
    shortcuts: false,
    panelOpen: false,
    onOpenPanel: ignore,
    onClosePanel: ignore,
    onSubmit: ignore,
    onCancel: ignore,
    submitting: false,
    submittingKind: null,
    errorMessage: null,
  });
  return <SessionQuestionnaireDockView model={model} />;
}

export function ApprovalControl() {
  return (
    <PermissionDockView
      agentName="s4-media-journal"
      countLabel={null}
      decide={ignore}
      decisionOptions={["allow-once", "allow-always", "reject-once"]}
      isSubmitting={false}
      permission={{
        requestId: "ask-command",
        toolId: "compozy__terminal_exec",
        toolName: "compozy__terminal_exec",
        toolInput: { command: "bash", args: ["scripts/fill-test-disk.sh", "--size=200m"] },
        action: "execute",
        resource: "",
      }}
      subject="bash scripts/fill-test-disk.sh --size=200m"
      terminalDetail={null}
    />
  );
}
