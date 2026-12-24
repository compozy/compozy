import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Lock } from "@compozy/ui/icons";

/** Sessions of the panel that this operator cannot read. */
export function UnavailableSessions({ count }: { count: number }) {
  const locale = useLocale();

  return (
    <p
      className="m-0 flex items-center gap-2 rounded-md px-1 py-1 text-meta text-muted-foreground"
      data-testid="panel-attention-unavailable"
    >
      <Lock aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
      {count === 1
        ? m.panels_1_session_is_unavailable({}, { locale })
        : m.panels_count_sessions_are_unavailable({ count }, { locale })}
    </p>
  );
}
