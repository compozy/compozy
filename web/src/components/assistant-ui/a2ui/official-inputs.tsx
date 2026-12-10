import { createComponentImplementation } from "@a2ui/react";
import { Checkbox, Label, Slider } from "@compozy/ui";
import { z } from "zod3";

import { dynamicBoolean, dynamicNumber, dynamicString } from "./official-schemas";

export const officialCheckBox = createComponentImplementation(
  {
    name: "CheckBox",
    schema: z.object({ label: dynamicString.optional(), value: dynamicBoolean }),
  },
  ({ props, accessibilityRef }) => (
    <div className="flex items-center gap-2">
      <Checkbox
        ref={accessibilityRef}
        aria-label={props.label}
        checked={props.value ?? false}
        onCheckedChange={value => props.setValue(value === true)}
      />
      {props.label ? <Label>{props.label}</Label> : null}
    </div>
  )
);

export const officialSlider = createComponentImplementation(
  {
    name: "Slider",
    schema: z.object({
      label: dynamicString.optional(),
      min: dynamicNumber.optional(),
      max: dynamicNumber.optional(),
      value: dynamicNumber,
      steps: dynamicNumber.optional(),
    }),
  },
  ({ props, accessibilityRef }) => {
    const min = props.min ?? 0;
    const max = props.max ?? 100;
    const steps = props.steps ?? 0;
    return (
      <div className="flex w-full flex-col gap-1.5">
        {props.label ? <Label>{props.label}</Label> : null}
        <Slider
          ref={accessibilityRef}
          aria-label={props.label ?? "Slider"}
          min={min}
          max={max}
          step={steps > 0 ? (max - min) / steps : undefined}
          value={props.value ?? min}
          onValueChange={value => {
            const next = Array.isArray(value) ? value[0] : value;
            if (typeof next === "number") props.setValue(next);
          }}
        />
      </div>
    );
  }
);
