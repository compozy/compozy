import { useId, useState } from "react";
import { Button, DateTimePicker, Popover, PopoverTrigger, PopoverContent } from "@compozy/ui";
import { CalendarClock } from "@compozy/ui/icons";

export interface JournalRange {
  preset?: string;
  since?: string;
  until?: string;
}

function journalPreset(label: string, now = new Date()): JournalRange {
  const start = new Date(now);
  if (label === "Last hour") start.setTime(now.getTime() - 3600000);
  else {
    start.setHours(0, 0, 0, 0);
    if (label === "Last 7 days") start.setDate(start.getDate() - 6);
    if (label === "Yesterday") {
      const until = new Date(start.getTime() - 1).toISOString();
      start.setDate(start.getDate() - 1);
      return { preset: label, since: start.toISOString(), until };
    }
  }
  return { preset: label, since: start.toISOString(), until: undefined };
}
export function rangeLabel(range: JournalRange) {
  if (range.preset) return range.preset;
  if (!range.since && !range.until) return "Time";
  const format = (date: string) =>
    new Date(date).toLocaleString(undefined, {
      month: "short",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
    });
  return [
    range.since ? format(range.since) : "Start",
    range.until ? format(range.until) : "Now",
  ].join(" – ");
}
export function JournalTime({
  range,
  onChange,
}: {
  range: JournalRange;
  onChange: (range: JournalRange) => void;
}) {
  const [open, setOpen] = useState(false);
  function apply(next: JournalRange) {
    onChange(next);
    setOpen(false);
  }
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button size="sm" variant="secondary" aria-label="Time range">
            <CalendarClock />
            <span className="max-w-36 truncate">{rangeLabel(range)}</span>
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
              {label}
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
        From
      </span>
      <DateTimePicker
        aria-labelledby={id + "from"}
        placeholder="Start time"
        minuteStep={5}
        value={since}
        onValueChange={setSince}
      />
      <span className="eyebrow" id={id + "to"}>
        To
      </span>
      <DateTimePicker
        aria-labelledby={id + "to"}
        placeholder="End time"
        minuteStep={5}
        defaultTime={[23, 55]}
        value={until}
        onValueChange={setUntil}
        aria-invalid={invalid}
      />
      {invalid && (
        <p className="text-small-body text-destructive" role="alert">
          The end must follow the start.
        </p>
      )}
      <Button size="sm" disabled={invalid || (!since && !until)} onClick={apply}>
        Apply range
      </Button>
    </div>
  );
}
