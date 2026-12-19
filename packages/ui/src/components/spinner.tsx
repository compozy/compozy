"use client";

import * as m from "@compozy/i18n/messages/ui";
import { useLocale } from "@compozy/i18n/react";
import { useReducedMotionConfig } from "motion/react";
import type * as React from "react";

import { Loader2Icon } from "../icons";
import { cn } from "../lib/utils";

// The standalone default is 16 px, set as `w-4 h-4` rather than `size-4` on
// purpose: a host's `[&_svg:not([class*='size-'])]` glyph ladder (Button, menu
// items) still reaches the spinner and sizes it like any other icon. An
// explicit `size-*` from the caller wins everywhere.
function Spinner({ className, ...props }: React.ComponentProps<"svg">) {
  const locale = useLocale();
  const reduced = useReducedMotionConfig();
  return (
    <Loader2Icon
      role="status"
      aria-label={m.ui_loading({}, { locale })}
      className={cn(
        "h-4 w-4",
        !reduced &&
          "animate-spin motion-reduce:animate-none in-data-[reduce-motion=true]:animate-none",
        className
      )}
      {...props}
    />
  );
}

export { Spinner };
