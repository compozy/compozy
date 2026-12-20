import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Pause } from "@compozy/ui/icons";

/** A queued row's state while it is held (S12): text plus glyph, never color alone. */
export function SessionQueuedHeld({ reason }: { reason?: string }) {
  const locale = useLocale();

  return (
    <span
      data-testid="composer-queued-held"
      className="inline-flex shrink-0 items-center gap-1.5 text-micro text-subtle tabular-nums"
    >
      <Pause aria-hidden="true" className="size-3" />
      {reason === "instance_archived"
        ? m.composer_held_agent_archived({}, { locale })
        : m.composer_held_until_it_resumes({}, { locale })}
    </span>
  );
}
