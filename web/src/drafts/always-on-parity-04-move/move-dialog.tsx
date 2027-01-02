/**
 * Move an always-on agent: the frame, the destination and the steps of the session move, around
 * the plan of the agent.
 */
import { MonitorUp, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DiffCard,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  dialogShellClass,
} from "@compozy/ui";

import {
  StepProgressList,
  type StepProgressItem,
} from "@/systems/computers/components/step-progress-list";
import { SessionMoveDestinationHero } from "@/systems/session/components/session-move-destination-hero";
import { SessionMoveRoute } from "@/systems/session/components/session-move-dialog-parts";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { HERE, targetsOf } from "./computers";
import { MOVE_COPY } from "./copy";
import { MovePlan, PlanLoading } from "./plan";

export type MovePhase = "loading" | "plan" | "blocked" | "definition" | "progress" | "failed";

export interface MoveDialogProps {
  phase: MovePhase;
  target: string;
  /** The step that runs or that failed, from 0. */
  step: number;
  pickerOpen?: boolean;
  onTarget: (target: string) => void;
  onMove: () => void;
  onCheckAgain: () => void;
  onCancelMove: () => void;
  onClose: () => void;
}

const DEFINITION_DIFF = [
  { id: "c1", kind: "context", text: "# Assistant" },
  { id: "d2", kind: "del", text: "Answer in the language of the customer." },
  { id: "a2", kind: "add", text: "Answer in English." },
  { id: "c3", kind: "context", text: "Check the inbox and the calendar." },
  { id: "a4", kind: "add", text: "Never write to a customer before 09:00." },
] as const;

export function MoveDialog(props: MoveDialogProps) {
  const t = useDraftCopy(MOVE_COPY);
  const { phase, target, onClose } = props;
  const title =
    phase === "progress" ? t.moving(target) : phase === "failed" ? t.failed(target) : t.title;
  return (
    <Dialog onOpenChange={open => !open && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader icon={MonitorUp} onClose={onClose} title={title} />
        <EntityDialogBody className="flex flex-col gap-4 pb-5">
          {phase === "progress" || phase === "failed" ? (
            <MoveSteps {...props} />
          ) : (
            <MoveChoice {...props} />
          )}
        </EntityDialogBody>
        <MoveFooter {...props} />
      </DialogContent>
    </Dialog>
  );
}

function MoveChoice({ phase, target, pickerOpen, onTarget }: MoveDialogProps) {
  const t = useDraftCopy(MOVE_COPY);
  const targets = targetsOf(t.refusals);
  return (
    <>
      <SessionMoveDestinationHero
        defaultPickerOpen={pickerOpen}
        defaultUnavailableOpen={pickerOpen}
        loading={phase === "loading"}
        onSelect={onTarget}
        selectedId={target}
        source={HERE}
        target={targets.find(row => row.computerId === target) ?? null}
        targets={targets}
      />
      <div className="border-t border-line-soft pt-4">
        {phase === "loading" ? <PlanLoading /> : null}
        {phase === "definition" ? <DefinitionDiffers target={target} /> : null}
        {phase === "plan" || phase === "blocked" ? (
          <MovePlan blocked={phase === "blocked"} />
        ) : null}
      </div>
    </>
  );
}

function DefinitionDiffers({ target }: { target: string }) {
  const t = useDraftCopy(MOVE_COPY);
  return (
    <div className="flex flex-col gap-4">
      <Alert variant="warning">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>{t.definition(target)}</AlertTitle>
        <AlertDescription>{t.definitionBody(target)}</AlertDescription>
      </Alert>
      <DiffCard
        additions={2}
        deletions={1}
        lines={DEFINITION_DIFF}
        path={`${HERE.name} → ${target}: AGENT.md`}
      />
    </div>
  );
}

function MoveSteps({ phase, target, step }: MoveDialogProps) {
  const t = useDraftCopy(MOVE_COPY);
  const failed = phase === "failed";
  const row = targetsOf(t.refusals).find(item => item.computerId === target) ?? null;
  const steps: StepProgressItem[] = t.steps(target).map((title, index) => ({
    id: title,
    title,
    status: index < step ? "done" : index > step ? "pending" : failed ? "failed" : "running",
    detail: index === 1 && step === 1 && !failed ? t.copied : undefined,
    caption: index === step && failed ? t.copyFailed(target) : undefined,
  }));
  return (
    <>
      <SessionMoveRoute source={HERE} target={row} />
      <StepProgressList steps={steps} />
      {failed ? (
        <p className="border-t border-line-soft pt-4 text-small-body text-pretty text-fg">
          {t.back}
        </p>
      ) : null}
    </>
  );
}

function MoveFooter(props: MoveDialogProps) {
  const t = useDraftCopy(MOVE_COPY);
  const { phase, target, step, onClose } = props;
  if (phase === "progress") {
    const committed = step >= 3;
    return (
      <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
        <span className="min-w-0 flex-1 text-form-hint text-pretty text-muted-foreground">
          {committed ? t.committed : t.keepsGoing}
        </span>
        {committed ? null : (
          <Button onClick={props.onCancelMove} type="button" variant="outline">
            {t.cancelMove}
          </Button>
        )}
      </DialogFooter>
    );
  }
  const stuck = phase === "blocked" || phase === "definition";
  return (
    <EntityDialogFooter
      cancelLabel={phase === "failed" ? t.close : t.cancel}
      hint={phase === "plan" ? t.stops : phase === "blocked" ? t.blockedHint : undefined}
      onCancel={onClose}
      onPrimary={stuck ? props.onCheckAgain : props.onMove}
      primaryDisabled={phase === "loading"}
      primaryLabel={stuck ? t.checkAgain : phase === "failed" ? t.tryAgain : t.move(target)}
    />
  );
}
