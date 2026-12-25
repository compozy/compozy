import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { CornerDownRight, Info } from "@compozy/ui/icons";

import { ConfirmDialog, Eyebrow, Field, FieldLabel, Textarea, useRelativeTick } from "@compozy/ui";

import type { LoopControlAnswer } from "../../lib/loop-node-controls";
import type { LoopNodeLifecycle } from "../../lib/loop-node-lifecycle";
import { loopNodeStateStrip } from "../../lib/loop-node-verb-copy";
import { LOOP_NODE_VERB_ICON_TONE, LOOP_NODE_VERB_ICONS } from "../../lib/loop-node-verb-icons";
import type { LoopRerunSet } from "../../lib/loop-rerun-set";
import { LoopControlAnswerAlert } from "./loop-control-answer-alert";

export interface LoopNodeRerunDialogProps {
  open: boolean;
  node: LoopNodeLifecycle | null;
  rerunSet: LoopRerunSet;
  isPending?: boolean;

  answer?: LoopControlAnswer | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (input: { reason: string }) => void;
}

type OpenLoopNodeRerunDialogProps = Omit<LoopNodeRerunDialogProps, "node"> & {
  node: LoopNodeLifecycle;
};

const SET_LABEL_ID = "loop-rerun-set-label";

export function LoopNodeRerunDialog({ node, ...props }: LoopNodeRerunDialogProps) {
  if (!node) return null;

  const formKey = [node.nodeId, node.generation, node.revision].join(":");
  return <LoopNodeRerunDialogForm key={formKey} {...props} node={node} />;
}

function LoopNodeRerunDialogForm({
  open,
  node,
  rerunSet,
  isPending,
  answer,
  onOpenChange,
  onConfirm,
}: OpenLoopNodeRerunDialogProps) {
  const locale = useLocale();
  const now = useRelativeTick(`${node.lastEvidenceAt}|${node.nextAttemptAt}`);

  const [reason, setReason] = useState("");
  const disabled = Boolean(isPending);
  const rerunNodes = rerunSet.rerunNodes;
  return (
    <ConfirmDialog
      cancelLabel={m.loops_cancel_2({}, { locale })}
      confirmButtonProps={{
        "data-testid": "loop-rerun-confirm",
        disabled: disabled || rerunNodes.length === 0,
      }}
      confirmLabel={m.loops_rerun({}, { locale })}
      contentProps={{ "data-testid": "loop-node-rerun-dialog" }}
      description={m.loops_starts_a_new_round_everything_else_carries_forward({}, { locale })}
      eyebrow={m.loops_node_2({}, { locale })}
      footNote={
        <>
          <Info aria-hidden="true" />
          <span>
            {m.loops_starts_a_new_round_from_round_generation(
              { generation: node.generation },
              { locale }
            )}
          </span>
        </>
      }
      icon={LOOP_NODE_VERB_ICONS.rerun}
      iconTone={LOOP_NODE_VERB_ICON_TONE.rerun}
      isPending={isPending}
      note={loopNodeStateStrip(node, now, locale)}
      noteTone="info"
      onConfirm={() => onConfirm({ reason })}
      onOpenChange={onOpenChange}
      open={open}
      title={m.loops_rerun_from_here_2({}, { locale })}
      tone="brand"
      body={
        <>
          {answer ? <LoopControlAnswerAlert answer={answer} /> : null}
          <section className="flex min-w-0 flex-col gap-1.5">
            <div className="flex items-baseline justify-between gap-2">
              <Eyebrow className="text-subtle" id={SET_LABEL_ID}>
                {m.loops_rerun_set({}, { locale })}
              </Eyebrow>
              <span className="font-mono text-mono-id text-faint">
                {countLabel(rerunNodes, locale)}
              </span>
            </div>
            <div
              aria-labelledby={SET_LABEL_ID}
              className="flex max-h-52 min-w-0 flex-col overflow-y-auto rounded-md bg-sunken px-3 focus-visible:shadow-focus-ring focus-visible:outline-none"
              data-testid="loop-rerun-set"
              role="group"
              tabIndex={0}
            >
              {rerunNodes.length === 0 ? (
                <p className="py-2.5 text-form-hint text-muted-foreground">
                  {m.loops_this_node_has_nothing_to_re_execute({}, { locale })}
                </p>
              ) : (
                rerunNodes.map((nodeId, index) => (
                  <div
                    className="flex min-h-8 items-center gap-2 border-t border-line-soft py-1 first:border-t-0"
                    data-testid={`loop-rerun-node-${nodeId}`}
                    key={nodeId}
                  >
                    <CornerDownRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
                    <span className="min-w-0 wrap-anywhere font-mono text-form-label text-fg-strong">
                      {nodeId}
                    </span>
                    <span className="ms-auto shrink-0 text-form-hint text-subtle">
                      {index === 0
                        ? m.loops_start({}, { locale })
                        : m.loops_dependent({}, { locale })}
                    </span>
                  </div>
                ))
              )}
            </div>
            <p className="text-form-hint text-muted-foreground" data-testid="loop-rerun-carried">
              {carriedLabel(rerunSet.carriedNodes.length, locale)}
            </p>
            <p className="text-form-hint text-subtle">
              {m.loops_this_preview_comes_from_the_pinned_graph_compozyos({}, { locale })}
            </p>
          </section>
          <Field>
            <FieldLabel htmlFor="loop-rerun-reason">
              {m.loops_reason({}, { locale })}{" "}
              <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
            </FieldLabel>
            <Textarea
              data-testid="loop-rerun-reason"
              disabled={disabled}
              id="loop-rerun-reason"
              onChange={event => setReason(event.target.value)}
              placeholder={m.loops_why_this_rerun({}, { locale })}
              rows={2}
              value={reason}
            />
          </Field>
        </>
      }
    />
  );
}

function countLabel(rerunNodes: readonly string[], locale = getLocale()): string {
  return `${rerunNodes.length} ${rerunNodes.length === 1 ? m.loops_node({}, { locale }) : m.loops_nodes({}, { locale })}`;
}

function carriedLabel(carried: number, locale = getLocale()): string {
  if (carried === 0) return m.loops_nothing_else_carries_forward({}, { locale });
  if (carried === 1) return m.loops_1_node_carries_forward_unchanged({}, { locale });
  return m.loops_carried_nodes_carry_forward_unchanged({ carried }, { locale });
}
