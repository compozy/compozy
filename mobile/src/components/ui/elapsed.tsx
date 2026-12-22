import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";

import { formatElapsed } from "@/lib/time";

import { Text, type TextProps } from "./text";

const TICK_MS = 1000;

export interface ElapsedProps extends Pick<TextProps, "variant" | "tone" | "weight" | "className"> {
  /** ISO time of the start. An empty or broken time draws nothing. */
  since: string;
}

/** The time that work has run, such as `42s` or `6m 12s`. It moves every second. */
export function Elapsed({ since, variant = "caption", tone = "muted", ...text }: ElapsedProps) {
  const locale = useLocale();
  const [now, setNow] = useState(() => Date.now());
  const startedAt = Date.parse(since);
  const known = !Number.isNaN(startedAt);

  useEffect(() => {
    if (!known) return;
    const timer = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(timer);
  }, [known]);

  if (!known) return null;
  return (
    <Text variant={variant} tone={tone} tabular numberOfLines={1} {...text}>
      {formatElapsed(now - startedAt, locale)}
    </Text>
  );
}
