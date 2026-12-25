import { useEffect, useMemo, useState } from "react";
import { useUniwind } from "uniwind";

import type { CodeScheme } from "@/theme/code-colors";

import { highlightCode, type CodeLine } from "./code-highlight";

/** Code that did not grow for this long gets its colors. */
const SETTLE_MS = 300;

interface CodeLines {
  /** The part with colors. It keeps its identity while the code grows. */
  lines: readonly CodeLine[];
  /** The text that arrived after that part. It is plain until the code settles. */
  rest: string;
}

/** The syntax colors for the theme on screen. */
export function useCodeScheme(): CodeScheme {
  const { theme } = useUniwind();
  return theme === "dark" ? "dark" : "light";
}

/**
 * Colors code that can still grow in a live answer. Each new token only adds plain text: one
 * highlight runs when the text stops. Code that is complete gets its colors on the first render.
 */
export function useCodeLines(code: string, language: string | undefined): CodeLines {
  const scheme = useCodeScheme();
  const [settled, setSettled] = useState(code);

  // Other code in the same place, such as a list row in a new use, did not grow. Color it now.
  const grew = code.startsWith(settled);
  if (!grew) setSettled(code);
  const colored = grew ? settled : code;

  useEffect(() => {
    if (colored === code) return;
    const timer = setTimeout(() => setSettled(code), SETTLE_MS);
    return () => clearTimeout(timer);
  }, [colored, code]);

  const lines = useMemo(
    () => highlightCode(colored, language, scheme),
    [colored, language, scheme]
  );
  return { lines, rest: code.slice(colored.length) };
}
