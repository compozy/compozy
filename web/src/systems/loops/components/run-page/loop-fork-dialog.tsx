import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { GitFork } from "@compozy/ui/icons";

import { ConfirmDialog, Label, RadioCardGroup, Textarea } from "@compozy/ui";

import {
  initialRunInputs,
  serializeRunInputs,
  missingRequiredInputs,
} from "../../lib/loop-run-form";
import type { LoopInputSchema } from "../../types";
import { LoopRunInputField } from "../run-form/loop-run-input-field";
import { loopInputCatalogNeeds } from "../../lib/loop-input-catalogs";
import { LoopInputCatalogBoundary } from "../input/loop-input-catalogs";

export interface LoopForkDialogProps {
  open: boolean;
  loopName: string;

  generations: readonly number[];
  defaultGeneration: number | null;

  inputSchema?: LoopInputSchema;

  sourceInputs: Readonly<Record<string, unknown>>;
  workspaceId?: string;
  isPending?: boolean;

  fieldErrors?: Readonly<Record<string, string>>;

  blockedReason?: string;
  onOpenChange: (open: boolean) => void;
  onSubmit: (input: {
    generation: number;
    inputs: Record<string, unknown>;
    reason: string;
  }) => void;
}

type OpenLoopForkDialogProps = Omit<LoopForkDialogProps, "open">;

const DIALOG_WIDTH = { className: "sm:max-w-(--width-modal-sm)" };

const forkDescriptionForLocale = (locale = getLocale()) =>
  m.loops_starts_a_new_run_from_this_round_the({}, { locale });

function forkInputs(
  schema: LoopInputSchema | undefined,
  sourceInputs: Readonly<Record<string, unknown>>
): Record<string, unknown> {
  return { ...initialRunInputs(schema), ...sourceInputs };
}

function matchesSource(
  inputs: Record<string, unknown>,
  sourceInputs: Readonly<Record<string, unknown>>
): boolean {
  const keys = new Set([...Object.keys(inputs), ...Object.keys(sourceInputs)]);
  for (const key of keys) {
    if (JSON.stringify(inputs[key]) !== JSON.stringify(sourceInputs[key])) return false;
  }
  return true;
}

export function LoopForkDialog({ open, ...props }: LoopForkDialogProps) {
  if (!open) return null;
  return <LoopForkDialogForm key={`${props.loopName}:${props.defaultGeneration}`} {...props} />;
}

function LoopForkDialogForm({
  loopName,
  generations,
  defaultGeneration,
  inputSchema,
  sourceInputs,
  workspaceId = "",
  isPending,
  fieldErrors,
  blockedReason,
  onOpenChange,
  onSubmit,
}: OpenLoopForkDialogProps) {
  const locale = useLocale();

  const [generation, setGeneration] = useState<number | null>(
    () => defaultGeneration ?? generations[0] ?? null
  );
  const [inputs, setInputs] = useState<Record<string, unknown>>(() =>
    forkInputs(inputSchema, sourceInputs)
  );
  const [reason, setReason] = useState("");
  const [submitAttempted, setSubmitAttempted] = useState(false);
  const entries = inputSchema ? Object.entries(inputSchema) : [];
  const missing = new Set(missingRequiredInputs(inputSchema, inputs));
  const blocked = Boolean(blockedReason);
  const isReplay = entries.length > 0 && matchesSource(inputs, sourceInputs);

  function errorFor(name: string): string | undefined {
    if (fieldErrors?.[name]) return fieldErrors[name];
    if (submitAttempted && missing.has(name))
      return m.loops_name_is_required_to_run_this_loop({ name }, { locale });
    return undefined;
  }

  function handleConfirm() {
    if (blocked || isPending) return;
    if (generation === null || missing.size > 0) {
      setSubmitAttempted(true);
      return;
    }
    onSubmit({ generation, inputs: serializeRunInputs(inputSchema, inputs), reason });
  }

  return (
    <ConfirmDialog
      cancelLabel={m.loops_cancel_2({}, { locale })}
      confirmButtonProps={{ "data-testid": "loop-fork-submit", disabled: blocked || isPending }}
      confirmLabel={m.loops_start_fork({}, { locale })}
      contentProps={{ "data-testid": "loop-fork-dialog", ...DIALOG_WIDTH }}
      description={forkDescriptionForLocale(locale)}
      eyebrow={m.loops_run_noun({}, { locale })}
      footNote={
        <>
          <GitFork aria-hidden="true" />
          <span>
            {generation === null
              ? m.loops_from_loopname({ loopName }, { locale })
              : m.loops_from_loopname_round_generation({ loopName, generation }, { locale })}
          </span>
        </>
      }
      icon={GitFork}
      iconTone="neutral"
      isPending={isPending}
      note={
        blockedReason ? (
          <>
            <span>{m.loops_this_round_cannot_be_forked_nothing_was_started({}, { locale })}</span>
            <span className="mt-1 block font-mono text-mono-id break-words text-subtle">
              {blockedReason}
            </span>
          </>
        ) : undefined
      }
      noteProps={{ "data-testid": "loop-fork-blocked" }}
      noteTone="neutral"
      onConfirm={handleConfirm}
      onOpenChange={onOpenChange}
      open
      title={m.loops_fork_from_here({}, { locale })}
      tone="brand"
      body={
        blocked ? null : (
          <>
            <div className="flex flex-col gap-1.5">
              <span className="eyebrow text-subtle" id="loop-fork-generation-label">
                {m.loops_round({}, { locale })}
              </span>
              <RadioCardGroup
                aria-labelledby="loop-fork-generation-label"
                className="gap-1.5"
                data-testid="loop-fork-generation"
                disabled={isPending}
                onValueChange={next => setGeneration(Number(next))}
                options={generations.map(value => ({
                  value: String(value),
                  title: m.loops_round_value({ value }, { locale }),
                  badge:
                    value === defaultGeneration ? (
                      <span className="font-mono text-mono-id text-faint">
                        {m.loops_inspected({}, { locale })}
                      </span>
                    ) : undefined,
                  "data-testid": `loop-fork-generation-${value}`,
                }))}
                value={generation === null ? null : String(generation)}
              />
            </div>
            {isReplay ? (
              <p className="rounded-md bg-info-tint px-3 py-2 text-form-hint leading-relaxed text-fg">
                {m.loops_nothing_is_overridden_this_replays_the_round_as({}, { locale })}
              </p>
            ) : null}
            {entries.length > 0 ? (
              <LoopInputCatalogBoundary
                workspaceId={workspaceId}
                needs={loopInputCatalogNeeds(inputSchema)}
              >
                <div className="flex flex-col gap-3">
                  <span className="eyebrow text-subtle">{m.loops_inputs({}, { locale })}</span>
                  {entries.map(([name, field]) => (
                    <div data-testid={`loop-fork-input-${name}`} key={name}>
                      <LoopRunInputField
                        disabled={isPending}
                        error={errorFor(name)}
                        field={field}
                        name={name}
                        onChange={value => setInputs(current => ({ ...current, [name]: value }))}
                        value={inputs[name]}
                      />
                    </div>
                  ))}
                </div>
              </LoopInputCatalogBoundary>
            ) : null}
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="loop-fork-reason">
                {m.loops_reason({}, { locale })}{" "}
                <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
              </Label>
              <Textarea
                data-testid="loop-fork-reason"
                disabled={isPending}
                id="loop-fork-reason"
                onChange={event => setReason(event.target.value)}
                rows={3}
                value={reason}
              />
            </div>
          </>
        )
      }
    />
  );
}
