import * as React from "react";

import { ChevronDownIcon } from "../icons";
import { cn } from "../lib/utils";
import { inputStyles } from "./input-styles";

type NativeSelectProps = Omit<React.ComponentProps<"select">, "size"> & {
  size?: "sm" | "default";
};

function NativeSelect({ className, size = "default", ...props }: NativeSelectProps) {
  return (
    <div
      className={cn(
        "group/native-select relative w-fit has-[select:disabled]:cursor-not-allowed",
        className
      )}
      data-slot="native-select-wrapper"
      data-size={size}
    >
      <select
        data-slot="native-select"
        data-size={size}
        className={cn(
          inputStyles,
          "h-input appearance-none py-0 pr-9 pl-3 text-small-body select-none disabled:pointer-events-none data-[size=sm]:h-control-compact data-[size=sm]:pr-8 data-[size=sm]:pl-2.5"
        )}
        {...props}
      />
      <ChevronDownIcon
        className="pointer-events-none absolute top-1/2 right-2.5 size-4 -translate-y-1/2 text-subtle select-none group-has-[select:focus-visible]/native-select:text-fg group-has-[select:disabled]/native-select:text-disabled"
        aria-hidden="true"
        data-slot="native-select-icon"
      />
    </div>
  );
}

function NativeSelectOption({ ...props }: React.ComponentProps<"option">) {
  return <option data-slot="native-select-option" {...props} />;
}

function NativeSelectOptGroup({ className, ...props }: React.ComponentProps<"optgroup">) {
  return <optgroup data-slot="native-select-optgroup" className={cn(className)} {...props} />;
}

export { NativeSelect, NativeSelectOptGroup, NativeSelectOption };
