import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Eyebrow } from "@compozy/ui";

export function InventoryHeadRow() {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-4 border-b border-line px-4 py-2">
      <Eyebrow className="min-w-0 flex-1 text-muted-foreground">
        {m.loops_step_2({}, { locale })}
      </Eyebrow>
      <Eyebrow className="hidden min-w-0 flex-1 text-muted-foreground @4xl/inventory:block">
        {m.loops_loop({}, { locale })}
      </Eyebrow>
      <Eyebrow className="hidden min-w-0 flex-1 text-muted-foreground @2xl/inventory:block">
        {m.loops_reason({}, { locale })}
      </Eyebrow>
      <Eyebrow className="w-24 shrink-0 text-right text-muted-foreground">
        {m.loops_time_in_state({}, { locale })}
      </Eyebrow>
      <span aria-hidden="true" className="size-3.5 shrink-0" />
    </div>
  );
}
