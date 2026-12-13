import { Input as InputPrimitive } from "@base-ui/react/input";
import type * as React from "react";

import { cn } from "../lib/utils";
import { inputStyles } from "./input-styles";

function Input({ className, type, ...props }: React.ComponentProps<"input">) {
  return (
    <InputPrimitive
      type={type}
      data-slot="input"
      className={cn(
        inputStyles,
        "h-input px-3 py-0 text-small-body file:inline-flex file:h-6 file:border-0 file:bg-transparent file:text-small-body file:font-medium file:text-fg disabled:pointer-events-none",
        className
      )}
      {...props}
    />
  );
}

export { Input };
