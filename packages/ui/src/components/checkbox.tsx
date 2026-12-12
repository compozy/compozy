import { Checkbox as CheckboxPrimitive } from "@base-ui/react/checkbox";

import { CheckIcon, MinusIcon } from "../icons";
import { cn } from "../lib/utils";
import { choiceIndicatorStyles, choiceStyles } from "./input-styles";

/** Render checked and mixed states through Base UI while preserving native checkbox props. */
function Checkbox({ className, indeterminate, ...props }: CheckboxPrimitive.Root.Props) {
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      indeterminate={indeterminate}
      className={cn(
        choiceStyles,
        "rounded-xs group-has-disabled/field:opacity-50 data-checked:text-primary-foreground",
        "aria-invalid:data-indeterminate:border-destructive data-invalid:data-indeterminate:border-destructive data-indeterminate:border-primary data-indeterminate:bg-primary data-indeterminate:text-primary-foreground",
        className
      )}
      {...props}
    >
      <CheckboxPrimitive.Indicator
        data-slot="checkbox-indicator"
        className={cn(
          "grid place-content-center text-current [&>svg]:size-3.5",
          choiceIndicatorStyles
        )}
      >
        {indeterminate ? <MinusIcon data-slot="checkbox-indeterminate-icon" /> : <CheckIcon />}
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  );
}

export { Checkbox };
