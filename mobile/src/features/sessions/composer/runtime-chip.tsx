import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { Chip, ProviderMark } from "@/components/ui";
import { modelName, type RuntimeIdentity } from "@/data/session-runtime";
import { cn } from "@/lib/cn";

import { effortLabel } from "./runtime-draft";

const BAR_HEIGHTS = [5, 7, 9, 11] as const;

const EFFORT_LEVEL: Record<string, number> = {
  none: 0,
  minimal: 1,
  low: 1,
  medium: 2,
  high: 3,
  xhigh: 4,
  max: 4,
  ultra: 4,
};

/** Four bars for the reasoning effort. An effort that the app does not know draws nothing. */
function EffortBars({ effort }: { effort: string }) {
  const level = EFFORT_LEVEL[effort];
  if (level === undefined) return null;
  return (
    <View className="flex-row items-end gap-0.5">
      {BAR_HEIGHTS.map((height, index) => (
        <View
          key={height}
          className={cn("w-0.75 rounded-xxs bg-foreground", index >= level && "opacity-25")}
          style={{ height }}
        />
      ))}
    </View>
  );
}

export interface RuntimeChipProps {
  /** Null while the session does not name what it runs. */
  runtime: RuntimeIdentity | null;
  /** Opens the runtime sheet. Without it the chip only shows the runtime. */
  onPress?: () => void;
}

/** What runs the next message. */
export function RuntimeChip({ runtime, onPress }: RuntimeChipProps) {
  const locale = useLocale();
  const model = runtime?.model?.trim();
  const effort = runtime?.reasoning_effort?.trim();
  const name = model ? modelName(model) : runtime?.provider;
  if (!name && !onPress) return null;
  const defaultModel = m.mobile_composer_runtime_default_model({}, { locale });
  const spoken = !name
    ? defaultModel
    : effort
      ? m.mobile_composer_runtime_spoken_model_effort(
          { model: name, effort: effortLabel(effort, locale) },
          { locale }
        )
      : m.mobile_composer_runtime_spoken_model({ model: name }, { locale });
  const chip = (
    <Chip
      label={name || defaultModel}
      accessibilityLabel={spoken}
      leading={<ProviderMark provider={runtime?.provider ?? null} size={15} />}
      trailing={effort ? <EffortBars effort={effort} /> : undefined}
      onPress={onPress}
    />
  );
  if (onPress) return <View className="shrink">{chip}</View>;
  return (
    <View className="shrink" accessible accessibilityRole="text" accessibilityLabel={spoken}>
      {chip}
    </View>
  );
}
