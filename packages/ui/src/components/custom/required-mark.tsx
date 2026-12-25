"use client";

import * as m from "@compozy/i18n/messages/ui";
import { useLocale } from "@compozy/i18n/react";
import type * as React from "react";

import { cn } from "../../lib/utils";
import { Eyebrow } from "./eyebrow";

export interface RequiredMarkProps extends React.ComponentProps<"span"> {
  /** Overrides the affix text; defaults to "required" in the interface language. */
  children?: React.ReactNode;
}

/**
 * Accent affix marking a field the contract rejects when empty.
 *
 * The designed entity editors mark required fields with an accent eyebrow next
 * to the label rather than an asterisk, so the requirement reads as words
 * instead of relying on a glyph. Pair it with real submit gating — the affix
 * announces the rule, it does not enforce it.
 */
function RequiredMark({ children, className, ...props }: RequiredMarkProps) {
  const locale = useLocale();
  return (
    <Eyebrow
      data-slot="required-mark"
      className={cn("ml-1.5 text-brand-strong", className)}
      {...props}
    >
      {children ?? m.ui_required({}, { locale })}
    </Eyebrow>
  );
}

export { RequiredMark };
