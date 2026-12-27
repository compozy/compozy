import { createComponentImplementation } from "@a2ui/react";
import { Checkbox, Label } from "@compozy/ui";
import * as m from "@compozy/i18n/messages/session_surfaces";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { z } from "zod3";

import { dynamicString, dynamicStringList } from "./official-schemas";

export const officialChoicePicker = createComponentImplementation(
  {
    name: "ChoicePicker",
    schema: z.object({
      label: dynamicString.optional(),
      variant: z.enum(["mutuallyExclusive", "multipleSelection"]).optional(),
      options: z.array(z.object({ label: dynamicString, value: z.string() })),
      value: dynamicStringList,
      displayStyle: z.enum(["checkbox", "chips"]).optional(),
      filterable: z.boolean().optional(),
    }),
  },
  ({ props, accessibilityRef }) => {
    const locale = useLocale();
    const id = useId();
    const resolved = props.value ?? [];
    const validSelection =
      Array.isArray(resolved) && resolved.every(value => typeof value === "string");
    if (!validSelection) {
      return (
        <p role="alert" className="text-transcript-caption text-destructive">
          {m.session_surfaces_surface_choice_invalid_selection({}, { locale })}
        </p>
      );
    }
    const selected = resolved as string[];
    const selectedValues = new Set(selected);
    return (
      <fieldset className="flex flex-col gap-1.5 border-0 p-0" ref={accessibilityRef}>
        {props.label ? (
          <legend className="text-transcript-caption text-muted-foreground">{props.label}</legend>
        ) : null}
        {props.options.map((option, index) => (
          <div className="flex items-center gap-2" key={option.value}>
            <Checkbox
              id={`${id}-${index}`}
              aria-label={option.label}
              checked={selectedValues.has(option.value)}
              onCheckedChange={checked => {
                const next =
                  props.variant === "multipleSelection"
                    ? checked === true
                      ? [...selected, option.value]
                      : selected.filter(value => value !== option.value)
                    : checked === true
                      ? [option.value]
                      : [];
                props.setValue(next);
              }}
            />
            <Label htmlFor={`${id}-${index}`}>{option.label}</Label>
          </div>
        ))}
      </fieldset>
    );
  }
);
