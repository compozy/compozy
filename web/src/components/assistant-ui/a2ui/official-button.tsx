import { createComponentImplementation } from "@a2ui/react";
import { Button } from "@compozy/ui";
import { z } from "zod3";

import { componentId, dynamicBoolean, eventAction } from "./official-schemas";

const variants = {
  default: "secondary",
  primary: "primary",
  destructive: "destructive",
  borderless: "link",
} as const;

export const officialButton = createComponentImplementation(
  {
    name: "Button",
    schema: z.object({
      child: componentId,
      action: eventAction,
      variant: z.enum(["default", "primary", "destructive", "borderless"]).optional(),
      disabled: dynamicBoolean.optional(),
    }),
  },
  ({ props, buildChild, accessibilityRef }) => (
    <Button
      ref={accessibilityRef}
      type="button"
      variant={variants[props.variant ?? "default"]}
      disabled={props.disabled ?? false}
      onClick={() => void props.action()}
    >
      {buildChild(props.child)}
    </Button>
  )
);
