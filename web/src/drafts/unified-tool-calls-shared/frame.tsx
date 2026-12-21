import { LocaleProvider } from "@compozy/i18n/react";
import { AntigravityLogo, ClaudeLogo, GeminiLogo, OpenAILogo } from "@compozy/ui/logos";
import { useState, type ReactNode } from "react";

import { PillGroup, StateGlyph, cn } from "@compozy/ui";

import { TranscriptColumn } from "../always-on-agents-shared/transcript";
import type { Harness } from "./types";
import { transcriptCopy, type TranscriptLocale } from "./use-transcript-copy";

export { AgentTurn, UserTurn } from "../always-on-agents-shared/transcript";

const harnessLogos = {
  AGY: AntigravityLogo,
  Claude: ClaudeLogo,
  Codex: OpenAILogo,
  Gemini: GeminiLogo,
};

export function HarnessLogo({ harness, className }: { harness: Harness; className?: string }) {
  const Logo = harnessLogos[harness];
  return <Logo aria-hidden="true" className={cn("size-4 shrink-0 text-fg", className)} />;
}

interface FrameProps {
  title: string;
  isRunning?: boolean;
  initialLocale?: TranscriptLocale;
  children: ReactNode | ((locale: TranscriptLocale) => ReactNode);
}

export function UnifiedTranscriptFrame({
  title,
  isRunning = false,
  initialLocale = "en",
  children,
}: FrameProps) {
  const [locale, setLocale] = useState(initialLocale);
  const t = transcriptCopy[locale];
  return (
    <LocaleProvider locale={locale}>
      <div lang={locale} className="flex h-dvh min-w-0 flex-col bg-canvas text-fg">
        <header className="flex shrink-0 items-center justify-between gap-3 border-b border-line-soft bg-rail px-3.5 py-2 sm:px-5">
          <div className="flex min-w-0 items-center gap-2 text-small-body">
            <StateGlyph
              size="sm"
              state={isRunning ? "running" : "done"}
              label={isRunning ? t.running : t.done}
            />
            <span className="hidden text-subtle sm:inline">{t.session}</span>
            <span aria-hidden="true" className="hidden text-faint sm:inline">
              /
            </span>
            <h1 className="font-medium wrap-anywhere">{title}</h1>
          </div>
          <PillGroup<TranscriptLocale>
            aria-label={t.language}
            className="shrink-0"
            size="sm"
            items={[
              { value: "en", label: "EN" },
              { value: "pt-BR", label: "PT-BR" },
            ]}
            value={locale}
            onChange={setLocale}
          />
        </header>
        <TranscriptColumn className="@container/transcript min-w-0 px-3.5 py-5 sm:px-6 sm:py-6">
          {typeof children === "function" ? children(locale) : children}
        </TranscriptColumn>
      </div>
    </LocaleProvider>
  );
}
