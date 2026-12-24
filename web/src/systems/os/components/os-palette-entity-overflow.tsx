import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";

/** A capped group says what it left out. */
export function OsPaletteEntityOverflow({ shown, total }: { shown: number; total: number }) {
  const locale = useLocale();
  if (total <= shown) return null;
  return (
    <div className="px-3 py-1 text-eyebrow text-faint">
      {m.shell_showing_of({ shown, total }, { locale })}
    </div>
  );
}
