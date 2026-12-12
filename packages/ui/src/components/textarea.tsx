import * as React from "react";

import { cn } from "../lib/utils";
import { inputStyles } from "./input-styles";

export type TextareaVariant = "default" | "mono";

export interface TextareaProps extends React.ComponentProps<"textarea"> {
  /** `mono` switches to `font-mono` + 12 px wave-2 / analysis §4. */
  variant?: TextareaVariant;
}

const VARIANT_CLASSNAME: Record<TextareaVariant, string> = {
  default: "text-small-body",
  mono: "font-mono text-form-label",
};

function Textarea({ className, variant = "default", ...props }: TextareaProps) {
  return (
    <textarea
      data-slot="textarea"
      data-variant={variant}
      className={cn(
        inputStyles,
        "flex field-sizing-content min-h-textarea-min px-3 py-2",
        VARIANT_CLASSNAME[variant],
        className
      )}
      {...props}
    />
  );
}

export { Textarea };
