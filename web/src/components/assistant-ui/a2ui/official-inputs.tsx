import { createComponentImplementation } from "@a2ui/react";
import { Checkbox, Label, Slider } from "@compozy/ui";
import * as m from "@compozy/i18n/messages/session_surfaces";
import { useLocale } from "@compozy/i18n/react";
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
    const locale = useLocale();
    const min = props.min ?? 0;
    const max = props.max ?? 100;
    const steps = props.steps ?? 0;
    const range = max - min;
    // A2UI `steps` is optional: without it the range is continuous, so a small
    // fraction of the range is used instead of Base UI's whole-unit default.
    const step = steps > 0 ? range / steps : range > 0 ? range / 1000 : 0.001;
    return (
      <div className="flex w-full flex-col gap-1.5">
        {props.label ? <Label>{props.label}</Label> : null}
        <Slider
          ref={accessibilityRef}
          aria-label={props.label ?? m.session_surfaces_surface_slider_aria_label({}, { locale })}
          min={min}
          max={max}
          step={step}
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
