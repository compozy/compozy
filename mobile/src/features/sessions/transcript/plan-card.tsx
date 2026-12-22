import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import Square from "lucide-react-native/icons/square";
import { View } from "react-native";

import { Icon, ProgressBar, StateGlyph, Text } from "@/components/ui";
import { cn } from "@/lib/cn";

import type { PlanStep, PlanStepState } from "./plan-model";

/** A step as a screen reader says it: its text, then its state. */
const SPOKEN_STEP = {
  done: m.mobile_transcript_step_done,
  active: m.mobile_transcript_step_active,
  pending: m.mobile_transcript_step_pending,
} as const satisfies Record<PlanStepState, unknown>;

function StepMark({ state, live }: { state: PlanStepState; live: boolean }) {
  if (state === "done") return <StateGlyph state="done" size={15} />;
  // Only a turn in progress works on a step, so an old plan does not spin.
  if (state === "active" && live) return <StateGlyph state="running" size={15} />;
  return (
    <View className="size-3.75 items-center justify-center">
      <Icon icon={Square} size={13} color="muted-foreground" />
    </View>
  );
}

export interface PlanCardProps {
  steps: readonly PlanStep[];
  /** The turn of the plan is in progress. */
  live: boolean;
}

/** The agent's plan with the state of each step. A later plan of the turn replaces it in place. */
export function PlanCard({ steps, live }: PlanCardProps) {
  const locale = useLocale();
  const done = steps.filter(step => step.state === "done").length;
  return (
    <View className="rounded-lg border border-line bg-card px-3.5 py-3">
      <View className="flex-row items-baseline justify-between gap-3 pb-2.5">
        <Text variant="meta" weight="semibold" accessibilityRole="header">
          {m.mobile_transcript_plan({}, { locale })}
        </Text>
        <Text variant="caption" tone="muted" tabular>
          {m.mobile_transcript_plan_progress({ done, total: steps.length }, { locale })}
        </Text>
      </View>
      <ProgressBar value={done / steps.length} />
      <View className="pt-1.5">
        {steps.map((step, index) => (
          <View
            // A plan has no step IDs, and an update sends all of its steps again.
            key={index}
            className={cn("flex-row gap-2.25 py-1", step.state === "done" && "opacity-75")}
            accessible
            accessibilityLabel={SPOKEN_STEP[step.state]({ text: step.text }, { locale })}
          >
            <View className="h-5.5 justify-center">
              <StepMark state={step.state} live={live} />
            </View>
            <Text
              variant="meta"
              tone={step.state === "active" ? "default" : "muted"}
              weight={step.state === "active" ? "medium" : "normal"}
              className="flex-1"
            >
              {step.text}
            </Text>
          </View>
        ))}
      </View>
    </View>
  );
}
