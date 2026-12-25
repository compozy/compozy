import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Ban, Hourglass, Info } from "@compozy/ui/icons";

import { ConfirmDialog, Label, RadioCard, Textarea, useRelativeTick } from "@compozy/ui";

import {
  loopNodeVerbCommitMode,
  type LoopControlAnswer,
  type LoopNodePauseMode,
  type LoopNodeVerb,
} from "../../lib/loop-node-controls";
import { isOpenWait, type LoopNodeLifecycle } from "../../lib/loop-node-lifecycle";
import { LOOP_NODE_VERB_ICON_TONE, LOOP_NODE_VERB_ICONS } from "../../lib/loop-node-verb-icons";
import { loopNodeStateStrip, loopNodeVerbConfirmCopy } from "../../lib/loop-node-verb-copy";
import { checkLoopWaitPayload, type LoopWaitPayloadCheck } from "../../lib/loop-node-wait-payload";
import { LoopControlAnswerAlert } from "./loop-control-answer-alert";

export interface LoopNodeVerbRequest {
  verb: LoopNodeVerb;
  node: LoopNodeLifecycle;
}

/** What the caller must POST once the operator confirms. */
export interface LoopNodeVerbCommit {
  verb: LoopNodeVerb;
  node: LoopNodeLifecycle;
  /** `drain`/`cancel` for pause, `plain`/`reset_attempts`/`immediate` for resume. */
  mode?: string;
  /** Raw JSON typed by the operator for a by-hand wait resume. */
  payload?: string;
  /** Optional provenance posted on pause and requeue. */
  reason?: string;
}

interface LoopNodeControlDialogProps {
  request: LoopNodeVerbRequest | null;
  isPending?: boolean;
  /** Deterministic daemon answer — rendered as information in the body. */
  answer?: LoopControlAnswer;
  /** Transport failure only. Deterministic answers must not land here. */
  error?: string;
  onOpenChange: (open: boolean) => void;
  onConfirm: (commit: LoopNodeVerbCommit) => void;
}

type OpenLoopNodeControlDialogProps = Omit<LoopNodeControlDialogProps, "request"> & {
  request: LoopNodeVerbRequest;
};

const pauseModeCopyForLocale = (
  locale = getLocale()
): Record<LoopNodePauseMode, { title: string; description: string; icon: typeof Hourglass }> => ({
  drain: {
    title: m.loops_let_the_current_attempt_finish({}, { locale }),
    description: m.loops_nothing_is_interrupted_the_lane_parks_once_the({}, { locale }),
    icon: Hourglass,
  },
  cancel: {
    title: m.loops_ask_the_current_attempt_to_stop({}, { locale }),
    description: m.loops_the_in_flight_attempt_is_asked_to_cancel({}, { locale }),
    icon: Ban,
  },
});

const DIALOG_WIDTH = { className: "sm:max-w-(--width-modal-sm)" };

/**
 * The confirm surface for every node verb (VC-R3). It always shows the strip of
 * *current* daemon state it is acting on, so a stale screen cannot lead to a
 * confident wrong click, and it carries the daemon's own rejection text inline
 * rather than throwing it away in a toast.
 */
export function LoopNodeControlDialog({ request, ...props }: LoopNodeControlDialogProps) {
  if (!request) return null;
  const formKey = [
    request.verb,
    request.node.nodeId,
    request.node.generation,
    request.node.revision,
  ].join(":");
  return <LoopNodeControlDialogForm key={formKey} {...props} request={request} />;
}

function LoopNodeControlDialogForm({
  request,
  isPending,
  answer,
  error,
  onOpenChange,
  onConfirm,
}: OpenLoopNodeControlDialogProps) {
  const locale = useLocale();
  const now = useRelativeTick(`${request.node.lastEvidenceAt}|${request.node.nextAttemptAt}`);

  const [pauseMode, setPauseMode] = useState<LoopNodePauseMode>("drain");
  const [payload, setPayload] = useState("");
  const [reason, setReason] = useState("");
  const copy = loopNodeVerbConfirmCopy(request.verb, request.node, locale);
  if (!copy) return null;
  const isWaitResume = request.verb === "resume-wait";
  const offersReason = request.verb === "pause" || request.verb === "requeue";
  const waitCheck = isWaitResume
    ? checkLoopWaitPayload(payload, request.node.waits.find(isOpenWait)?.expect, locale)
    : null;
  const waitInvalid = waitCheck !== null && !waitCheck.ok;
  const confirmDisabled = Boolean(isPending) || waitInvalid;
  return (
    <ConfirmDialog
      cancelLabel={copy.cancelLabel}
      confirmButtonProps={
        copy.tone === "destructive"
          ? { disabled: confirmDisabled, variant: "destructive-solid" }
          : { disabled: confirmDisabled }
      }
      confirmLabel={copy.confirmLabel}
      contentProps={{ "data-testid": "loop-node-control-dialog", ...DIALOG_WIDTH }}
      description={copy.body}
      error={error}
      eyebrow={copy.eyebrow}
      footNote={
        copy.micro ? (
          <>
            <Info aria-hidden="true" />
            <span>{copy.micro}</span>
          </>
        ) : undefined
      }
      icon={LOOP_NODE_VERB_ICONS[request.verb]}
      iconTone={LOOP_NODE_VERB_ICON_TONE[request.verb]}
      isPending={isPending}
      note={loopNodeStateStrip(request.node, now, locale)}
      noteTone="info"
      onConfirm={() =>
        onConfirm({
          verb: request.verb,
          node: request.node,
          mode: loopNodeVerbCommitMode(request.verb, pauseMode),
          payload: isWaitResume ? payload : undefined,
          reason: offersReason ? reason : undefined,
        })
      }
      onOpenChange={onOpenChange}
      open
      title={copy.title}
      tone={copy.tone}
      body={
        <>
          {answer ? <LoopControlAnswerAlert answer={answer} /> : null}
          {request.verb === "pause" ? (
            <PauseModeFieldset onSelect={setPauseMode} selected={pauseMode} />
          ) : null}
          {waitCheck ? (
            <WaitPayloadField
              check={waitCheck}
              invalid={waitInvalid}
              onChange={setPayload}
              value={payload}
            />
          ) : null}
          {offersReason ? <ReasonField onChange={setReason} value={reason} /> : null}
        </>
      }
    />
  );
}

function PauseModeFieldset({
  selected,
  onSelect,
}: {
  selected: LoopNodePauseMode;
  onSelect: (mode: LoopNodePauseMode) => void;
}) {
  const locale = useLocale();

  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="sr-only">
        {m.loops_what_happens_to_the_attempt_already_in_flight({}, { locale })}
      </legend>
      {(Object.keys(pauseModeCopyForLocale(locale)) as LoopNodePauseMode[]).map(mode => (
        <RadioCard
          data-testid={`loop-node-pause-mode-${mode}`}
          description={pauseModeCopyForLocale(locale)[mode].description}
          icon={pauseModeCopyForLocale(locale)[mode].icon}
          iconWellSize="lg"
          key={mode}
          onSelect={() => onSelect(mode)}
          selected={selected === mode}
          title={pauseModeCopyForLocale(locale)[mode].title}
        />
      ))}
    </fieldset>
  );
}

function WaitPayloadField({
  value,
  check,
  invalid,
  onChange,
}: {
  value: string;
  check: LoopWaitPayloadCheck;
  invalid: boolean;
  onChange: (value: string) => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor="loop-node-wait-payload">{m.loops_data({}, { locale })}</Label>
      <Textarea
        aria-invalid={invalid || undefined}
        className="font-mono text-mono-id"
        data-testid="loop-node-wait-payload"
        id="loop-node-wait-payload"
        onChange={event => onChange(event.target.value)}
        rows={4}
        value={value}
      />
      {check.hint ? (
        <p className="font-mono text-form-hint text-subtle" data-testid="loop-node-wait-expect">
          {check.hint}
        </p>
      ) : null}
      {check.error ? (
        <p
          className="text-form-hint text-destructive"
          data-testid="loop-node-wait-invalid"
          role="alert"
        >
          {check.error}
        </p>
      ) : null}
    </div>
  );
}

function ReasonField({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor="loop-node-reason">
        {m.loops_reason({}, { locale })}{" "}
        <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
      </Label>
      <Textarea
        data-testid="loop-node-reason"
        id="loop-node-reason"
        onChange={event => onChange(event.target.value)}
        rows={3}
        value={value}
      />
    </div>
  );
}
