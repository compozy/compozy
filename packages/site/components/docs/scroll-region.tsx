"use client";

import * as m from "@compozy/i18n/messages/docs_ui";
import { cn, useOverflowFocus } from "@compozy/ui";
import type { CSSProperties, ReactNode } from "react";

import { FOCUS } from "@/components/site/layout";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/**
 * A box that scrolls sideways. Only when its content is wider than the box, the keyboard can focus
 * it and a screen reader reads it as a region. A page of short commands gets no more tab stops.
 */
export function ScrollRegion({
  as: Box = "div",
  content,
  className,
  style,
  children,
}: {
  as?: "div" | "pre" | "code";
  /** What the reader scrolls: it gives the region its name. */
  content: "code" | "table";
  className?: string;
  style?: CSSProperties;
  children: ReactNode;
}) {
  const locale = useSiteLocale();
  const { ref, tabIndex } = useOverflowFocus();
  const label =
    content === "table" ? m.docs_ui_table({}, { locale }) : m.docs_ui_code({}, { locale });
  const region = tabIndex === undefined ? {} : { tabIndex, role: "region", "aria-label": label };
  return (
    <Box
      ref={ref}
      {...region}
      className={cn("overflow-x-auto focus-visible:ring-inset", FOCUS, className)}
      style={style}
    >
      {children}
    </Box>
  );
}
