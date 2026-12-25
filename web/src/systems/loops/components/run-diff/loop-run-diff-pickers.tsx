import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import {
  Label,
  PillGroup,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  type PillGroupItem,
} from "@compozy/ui";

import { LoopStatusMark } from "../loop-status-mark";

type LoopDiffMode = "generation" | "run";

export interface LoopRunDiffPickersProps {
  mode: LoopDiffMode;
  generations: readonly number[];
  baseGeneration: number | null;
  againstGeneration: number | null;

  runs: readonly { id: string; label: string }[];
  againstRunId: string;
  /** Resolved base-side status; rendered only once the diff view model exists. */
  baseStatus?: string;
  /** Resolved against-side status; rendered only once the diff view model exists. */
  againstStatus?: string;
  onModeChange: (mode: LoopDiffMode) => void;
  onBaseGenerationChange: (generation: number) => void;
  onAgainstGenerationChange: (generation: number) => void;
  onAgainstRunChange: (runId: string) => void;
}

interface GenerationSelectProps {
  generations: readonly number[];
  id: string;
  label: string;
  onChange: (generation: number) => void;
  status?: string;
  testId: string;
  value: number | null;
}

const PICKER_CLASS = "w-full @xl/comparison:w-44";

function GenerationSelect({
  generations,
  id,
  label,
  onChange,
  status,
  testId,
  value,
}: GenerationSelectProps) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-1.5 @max-xl/comparison:w-full">
      <Label className="eyebrow text-subtle" htmlFor={id}>
        {label}
      </Label>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Select
          disabled={generations.length === 0}
          onValueChange={next => {
            if (typeof next === "string" && next !== "") onChange(Number(next));
          }}
          value={value === null ? "" : String(value)}
        >
          <SelectTrigger className={PICKER_CLASS} data-testid={testId} id={id} size="sm">
            <SelectValue>
              {value === null ? "—" : m.loops_round_value({ value }, { locale })}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {generations.map(generation => (
              <SelectItem key={generation} value={String(generation)}>
                {m.loops_round_generation_2({ generation }, { locale })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {status ? <LoopStatusMark size="xs" status={status} /> : null}
      </div>
    </div>
  );
}

export function LoopRunDiffPickers({
  mode,
  generations,
  baseGeneration,
  againstGeneration,
  runs,
  againstRunId,
  baseStatus,
  againstStatus,
  onModeChange,
  onBaseGenerationChange,
  onAgainstGenerationChange,
  onAgainstRunChange,
}: LoopRunDiffPickersProps) {
  const locale = useLocale();

  const fieldId = useId();
  const modeItems: PillGroupItem<LoopDiffMode>[] = [
    {
      value: "generation",
      label: m.loops_round({}, { locale }),
      testId: "loop-diff-mode-generation",
    },
    {
      value: "run",
      label: m.loops_run_noun({}, { locale }),
      disabled: runs.length === 0,
      testId: "loop-diff-mode-run",
    },
  ];
  const againstRunLabel =
    againstRunId === "" ? "—" : (runs.find(run => run.id === againstRunId)?.label ?? againstRunId);
  return (
    <div className="flex flex-wrap items-end gap-x-4 gap-y-3" data-testid="loop-diff-pickers">
      <div className="flex flex-col gap-1.5">
        <span className="eyebrow text-subtle">{m.loops_compare({}, { locale })}</span>
        <PillGroup
          aria-label={m.loops_what_to_compare_against({}, { locale })}
          items={modeItems}
          onChange={onModeChange}
          value={mode}
        />
      </div>
      <GenerationSelect
        generations={generations}
        id={`${fieldId}-base`}
        label={m.loops_base({}, { locale })}
        onChange={onBaseGenerationChange}
        status={baseStatus}
        testId="loop-diff-base-generation"
        value={baseGeneration}
      />
      {mode === "generation" ? (
        <GenerationSelect
          generations={generations}
          id={`${fieldId}-against`}
          label={m.loops_against({}, { locale })}
          onChange={onAgainstGenerationChange}
          status={againstStatus}
          testId="loop-diff-against-generation"
          value={againstGeneration}
        />
      ) : (
        <div className="flex min-w-0 flex-col gap-1.5 @max-xl/comparison:w-full">
          <Label className="eyebrow text-subtle" htmlFor={`${fieldId}-run`}>
            {m.loops_against({}, { locale })}
          </Label>
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Select
              disabled={runs.length === 0}
              onValueChange={next => {
                if (typeof next === "string") onAgainstRunChange(next);
              }}
              value={againstRunId}
            >
              <SelectTrigger
                className={PICKER_CLASS}
                data-testid="loop-diff-against-run"
                id={`${fieldId}-run`}
                size="sm"
              >
                <SelectValue>{againstRunLabel}</SelectValue>
              </SelectTrigger>
              <SelectContent>
                {runs.map(run => (
                  <SelectItem key={run.id} value={run.id}>
                    {run.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {againstStatus ? <LoopStatusMark size="xs" status={againstStatus} /> : null}
          </div>
        </div>
      )}
    </div>
  );
}
