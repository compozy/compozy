"use client";

import { cn } from "@compozy/ui";
import { COMPOZY_CODE_THEMES } from "@compozy/ui/lib/code-theme";
import { defaultShikiFactory } from "fumadocs-core/highlight/shiki/full";
import { useShikiDynamic } from "fumadocs-core/highlight/shiki/react";
import { useRef, type ReactNode } from "react";

import { FOCUS } from "@/components/docs/docs-classes";
import { useNearViewport } from "@/components/site/hooks/use-near-viewport";

/** `ApiCode` owns the `pre` and the `code`, so only the coloured lines come from Shiki. */
function Lines({ children }: { children?: ReactNode }) {
  return children;
}

/** The plain text until Shiki answers, and also when Shiki cannot load. */
function Tokens({ code, lang }: { code: string; lang: string }) {
  return useShikiDynamic(
    () => defaultShikiFactory.getOrInit(),
    code,
    {
      lang,
      themes: { light: COMPOZY_CODE_THEMES.light, dark: COMPOZY_CODE_THEMES.dark },
      defaultColor: false,
      defaultValue: code,
      components: { pre: Lines, code: Lines },
    },
    [code, lang]
  );
}

/**
 * One request or response sample. The page carries its plain text, and Shiki colours it when the
 * reader comes near. The Sessions page has 110 samples: their coloured HTML was 9 MB and 117,000
 * elements.
 */
export function ApiCode({ code, lang }: { code: string; lang: string }) {
  const frame = useRef<HTMLPreElement>(null);
  const near = useNearViewport(frame);
  return (
    <pre
      ref={frame}
      tabIndex={0}
      className={cn(
        "shiki m-0 max-h-[600px] overflow-auto px-4 py-3.5 font-mono text-[13.5px]/[1.6] text-fg [&_.line]:px-0!",
        FOCUS
      )}
    >
      <code>{near ? <Tokens key={code} code={code} lang={lang} /> : code}</code>
    </pre>
  );
}
