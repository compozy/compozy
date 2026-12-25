import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useId, useState } from "react";
import { Button, DateTimePicker, Popover, PopoverTrigger, PopoverContent } from "@compozy/ui";
import { CalendarClock } from "@compozy/ui/icons";

import { journalPreset, rangeLabel, type JournalRange } from "../lib/browser-journal-range";

export function JournalTime({
  range,
  onChange,
}: {
  range: JournalRange;
  onChange: (range: JournalRange) => void;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  function apply(next: JournalRange) {
    onChange(next);
    setOpen(false);
  }
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button size="sm" variant="secondary" aria-label={m.browser_time_range({}, { locale })}>
            <CalendarClock />
            <span className="max-w-36 truncate">{rangeLabel(range, locale)}</span>
          </Button>
        }
      />
      <PopoverContent align="end" className="w-80 space-y-3">
        <div className="flex flex-wrap gap-1">
          {["Last hour", "Today", "Yesterday", "Last 7 days"].map(label => (
            <Button
              variant="ghost"
              size="sm"
              key={label}
              onClick={() => apply(journalPreset(label))}
            >
              {rangeLabel({ preset: label }, locale)}
            </Button>
          ))}
        </div>
        <JournalCustomRange range={range} onApply={apply} />
      </PopoverContent>
    </Popover>
  );
}
export function JournalCustomRange({
  range,
  onApply,
}: {
  range: JournalRange;
  onApply: (range: JournalRange) => void;
}) {
  const locale = useLocale();

  const [since, setSince] = useState(() => (range.since ? new Date(range.since) : null));
  const [until, setUntil] = useState(() => (range.until ? new Date(range.until) : null));
  const invalid = Boolean(since && until && since > until);
  const id = useId();
  function apply() {
    const end = until && new Date(until);
    end?.setSeconds(59, 999);
    onApply({ preset: undefined, since: since?.toISOString(), until: end?.toISOString() });
  }
  return (
    <div className="space-y-2">
      <span className="eyebrow" id={id + "from"}>
        {m.browser_from({}, { locale })}
      </span>
      <DateTimePicker
        aria-labelledby={id + "from"}
        placeholder={m.browser_start_time({}, { locale })}
        minuteStep={5}
        value={since}
        onValueChange={setSince}
      />
      <span className="eyebrow" id={id + "to"}>
        {m.browser_to({}, { locale })}
      </span>
      <DateTimePicker
        aria-labelledby={id + "to"}
        placeholder={m.browser_end_time({}, { locale })}
        minuteStep={5}
        defaultTime={[23, 55]}
        value={until}
        onValueChange={setUntil}
        aria-invalid={invalid}
      />
      {invalid && (
        <p className="text-small-body text-destructive" role="alert">
          {m.browser_the_end_must_follow_the_start({}, { locale })}
        </p>
      )}
      <Button size="sm" disabled={invalid || (!since && !until)} onClick={apply}>
        {m.browser_apply_range({}, { locale })}
      </Button>
    </div>
  );
}
