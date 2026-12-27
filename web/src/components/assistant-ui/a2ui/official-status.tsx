import { createComponentImplementation } from "@a2ui/react";
import { Pill, Progress } from "@compozy/ui";
import * as m from "@compozy/i18n/messages/session_surfaces";
import { useLocale } from "@compozy/i18n/react";
import { z } from "zod3";

import { dynamicNumber, dynamicString } from "./official-schemas";

const toneSchema = z.enum(["neutral", "success", "warning", "danger"]).optional();
const pillTones = {
  neutral: "neutral",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;
const progressTones = {
  neutral: "brand",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

export const officialPill = createComponentImplementation(
  { name: "Pill", schema: z.object({ label: dynamicString, tone: toneSchema }) },
  ({ props }) => <Pill tone={pillTones[props.tone ?? "neutral"]}>{props.label}</Pill>
);

export const officialProgressBar = createComponentImplementation(
  {
    name: "ProgressBar",
    schema: z.object({ value: dynamicNumber, label: dynamicString.optional(), tone: toneSchema }),
  },
  ({ props, accessibilityRef }) => {
    const locale = useLocale();
    return (
      <div className="flex w-full flex-col gap-1">
        {props.label ? (
          <span className="text-transcript-caption text-muted-foreground">{props.label}</span>
        ) : null}
        <Progress
          ref={accessibilityRef}
          aria-label={props.label ?? m.session_surfaces_surface_progress_aria_label({}, { locale })}
          tone={progressTones[props.tone ?? "neutral"]}
          value={Math.round(Math.min(1, Math.max(0, props.value ?? 0)) * 100)}
        />
      </div>
    );
  }
);
