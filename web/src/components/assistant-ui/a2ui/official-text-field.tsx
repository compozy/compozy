import { createComponentImplementation } from "@a2ui/react";
import { Input, Label, Textarea } from "@compozy/ui";
import { z } from "zod3";

import { dynamicString } from "./official-schemas";

export const officialTextField = createComponentImplementation(
  {
    name: "TextField",
    schema: z.object({
      label: dynamicString.optional(),
      value: dynamicString,
      placeholder: dynamicString.optional(),
      variant: z.enum(["shortText", "longText", "number", "obscured"]).optional(),
    }),
  },
  ({ props, accessibilityRef }) => {
    const shared = {
      "aria-label": props.label,
      placeholder: props.placeholder,
      value: props.value ?? "",
      onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
        props.setValue(event.target.value),
    };
    return (
      <div className="flex w-full flex-col gap-1.5">
        {props.label ? <Label>{props.label}</Label> : null}
        {props.variant === "longText" ? (
          <Textarea {...shared} ref={accessibilityRef} />
        ) : (
          <Input
            {...shared}
            ref={accessibilityRef}
            inputMode={props.variant === "number" ? "numeric" : undefined}
            type={props.variant === "obscured" ? "password" : "text"}
          />
        )}
      </div>
    );
  }
);
