/** The app window around a screen, with the language, width and text size under review. */
import { LocaleProvider } from "@compozy/i18n/react";
import { useEffect, type ReactNode } from "react";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useReviewOptions } from "./use-review-options";

export function ReviewFrame({
  state,
  title,
  glyph,
  children,
}: {
  state: string;
  title: ReactNode;
  glyph: ReactNode;
  children: ReactNode;
}) {
  const { locale, width, textScale } = useReviewOptions(state);
  // The type tokens resolve on the root element, as the Appearance setting does.
  useEffect(() => {
    document.documentElement.style.setProperty("--user-text-scale", String(textScale));
  }, [textScale]);
  // A window narrower than the screen, on its own: the shell around it does not change its layout.
  const content = width ? (
    <div
      className="flex h-dvh flex-col overflow-hidden border-r border-line bg-canvas"
      data-slot="os-window-narrow"
      style={{ width }}
    >
      {children}
    </div>
  ) : (
    <DraftShell
      app="dashboard"
      glyph={glyph}
      notifications={0}
      scope="storefront"
      sessionBadge={0}
      title={title}
    >
      {children}
    </DraftShell>
  );
  return (
    <LocaleProvider locale={locale}>
      <div className="contents" lang={locale}>
        {content}
      </div>
    </LocaleProvider>
  );
}
