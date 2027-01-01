/** What a restart did to one conversation: a quiet line, or a row with its reason and one action. */
import { RefreshCw, SquareTerminal, TriangleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Marker } from "@compozy/ui";

import { useSessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import { PermissionDockView } from "@/systems/session/components/permission-dock-view";
import { SessionQuestionnaireDockView } from "@/systems/session/components/session-questionnaire-dock";
import { questionnaireFromPending } from "@/systems/session/lib/session-questionnaire";
import { questionnairePendingFixture } from "@/systems/session/mocks/session-questionnaire-fixtures";

const ignore = () => undefined;

/** Nothing to do: the restart is one line in the history. */
export function RestartLine({ children }: { children: ReactNode }) {
  return (
    <Marker icon={<RefreshCw />} tone="neutral">
      {children}
    </Marker>
  );
}

export interface RestartTurnNoticeProps {
  kind?: "interrupted" | "terminal";
  title: string;
  /** Why it did not continue, or what to do first. */
  reason: string;
  actions?: ReactNode;
}

/** The turn stopped here. The row says why, and carries the action only when it can work. */
export function RestartTurnNotice({
  kind = "interrupted",
  title,
  reason,
  actions,
}: RestartTurnNoticeProps) {
  return (
    <section
      aria-label={title}
      className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-lg bg-surface px-4 py-3"
    >
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-2.5">
        {kind === "interrupted" ? (
          <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-attn" />
        ) : (
          <SquareTerminal aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-subtle" />
        )}
        <div className="flex min-w-0 flex-col gap-0.5">
          <p className="text-body font-medium text-fg-strong">{title}</p>
          <p className="text-small-body text-pretty text-muted-foreground">{reason}</p>
        </div>
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </section>
  );
}

export function ContinueButton({ onClick }: { onClick: () => void }) {
  return (
    <Button onClick={onClick} size="sm" type="button" variant="primary">
      Continue
    </Button>
  );
}

const CURRENCY = questionnaireFromPending(
  questionnairePendingFixture({
    requestId: "ask-currency",
    questions: [
      {
        question: "Which currency does the refund use?",
        description: "The order was paid in BRL, and the payout account is in USD.",
        choices: ["BRL, like the order", "USD, like the payout"],
        choice_descriptions: [
          "The customer gets the exact amount back.",
          "The ledger needs no conversion entry.",
        ],
        recommended: 0,
      },
    ],
  })
);

/** The production question dock. One line says that the question is older than the restart. */
export function EarlierQuestionDock({ onAnswer }: { onAnswer: () => void }) {
  const model = useSessionQuestionnaireModel({
    questionnaire: CURRENCY,
    shortcuts: false,
    panelOpen: false,
    onOpenPanel: null,
    onClosePanel: ignore,
    onSubmit: onAnswer,
    onCancel: onAnswer,
    submitting: false,
    submittingKind: null,
    errorMessage: null,
  });
  return <SessionQuestionnaireDockView model={model} />;
}

export function RepeatedPermissionDock({ onDecide }: { onDecide: () => void }) {
  return (
    <PermissionDockView
      agentName="Claude"
      countLabel={null}
      decide={onDecide}
      decisionOptions={["allow-once", "allow-always", "reject-once"]}
      isSubmitting={false}
      permission={{
        requestId: "ask-migrate",
        toolId: "compozy__terminal_exec",
        toolName: "compozy__terminal_exec",
        toolInput: { command: "pnpm", args: ["db:migrate"] },
        action: "execute",
        resource: "",
      }}
      subject="pnpm db:migrate"
      terminalDetail={null}
    />
  );
}
