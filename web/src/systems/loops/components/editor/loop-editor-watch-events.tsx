import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Plus, X } from "@compozy/ui/icons";

import { Button, Label, NativeSelect, NativeSelectOption, Pill } from "@compozy/ui";
import { LOOP_WATCH_EVENT_KINDS } from "@/generated/loop-enums";

import { useLocalRowKeys } from "@/hooks/use-local-row-keys";
import type { LoopReferenceSuggestion } from "../../lib/loop-references";
import { LoopReferenceInput } from "./loop-reference-input";

type Subscription = Record<string, unknown> & { kind?: string; filter?: string };

interface LoopEditorWatchEventsProps {
  value: unknown;
  onChange: (subscriptions: Subscription[]) => void;
  suggestions?: readonly LoopReferenceSuggestion[];
  disabled?: boolean;
}

// The default kind for a freshly added row — the first supported phase-A kind. The full
// option list is the GENERATED matrix (`LOOP_WATCH_EVENT_KINDS`, sourced from the Go
// SupportedWatchEvents registry) so the select never hand-authors the enum.
const DEFAULT_WATCH_EVENT_KIND = LOOP_WATCH_EVENT_KINDS[0];
const EMPTY_REFERENCE_SUGGESTIONS: readonly LoopReferenceSuggestion[] = [];

function asSubscriptions(value: unknown): Subscription[] {
  return Array.isArray(value)
    ? (value.filter(item => item && typeof item === "object") as Subscription[])
    : [];
}

function str(value: unknown): string {
  return typeof value === "string" ? value : "";
}

/**
 * The watch-events subscription list editor (WS1): one row per subscription with a kind
 * select fed by the generated supported-kind matrix and a CEL filter over `event` /
 * `inputs` / `nodes`. Editing writes the whole `events` array back through the codec
 * verbatim; the shared linter owns kind/filter validation on publish.
 */
export function LoopEditorWatchEvents({
  value,
  onChange,
  suggestions = EMPTY_REFERENCE_SUGGESTIONS,
  disabled = false,
}: LoopEditorWatchEventsProps) {
  const locale = useLocale();

  const subscriptions = asSubscriptions(value);
  // Row IDs are component-local: they stabilize editor instances without entering the loop DSL.
  const rowKeys = useLocalRowKeys(subscriptions, "watch-event");

  const update = (index: number, patch: Record<string, unknown>) => {
    onChange(subscriptions.map((entry, i) => (i === index ? { ...entry, ...patch } : entry)));
  };
  const remove = (index: number) => {
    rowKeys.remove(index);
    onChange(subscriptions.filter((_, i) => i !== index));
  };
  const add = () => {
    rowKeys.append();
    onChange([...subscriptions, { kind: DEFAULT_WATCH_EVENT_KIND }]);
  };

  return (
    <div className="flex flex-col gap-2" data-testid="loop-editor-watch-events">
      {subscriptions.map((subscription, index) => (
        <div key={rowKeys.keys[index]} className="rounded-md bg-sunken p-2.5">
          <div className="mb-2 flex items-center gap-2">
            <Pill size="xs" tone="neutral">
              {m.loops_event_2({}, { locale })}
            </Pill>
            <span className="font-mono text-mono-id text-fg-strong">#{index + 1}</span>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              disabled={disabled}
              onClick={() => remove(index)}
              aria-label={m.loops_remove_subscription_value({ value: index + 1 }, { locale })}
              className="ml-auto"
            >
              <X aria-hidden="true" />
            </Button>
          </div>
          <div className="flex flex-col gap-2">
            <Label className="text-badge text-faint">
              {m.loops_kind_2({}, { locale })}
              <NativeSelect
                className="mt-1"
                value={str(subscription.kind) || DEFAULT_WATCH_EVENT_KIND}
                disabled={disabled}
                onChange={event => update(index, { kind: event.target.value })}
                aria-label={m.loops_subscription_value_kind({ value: index + 1 }, { locale })}
                data-testid={`loop-watch-event-kind-${index}`}
              >
                {LOOP_WATCH_EVENT_KINDS.map(option => (
                  <NativeSelectOption key={option} value={option}>
                    {option}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Label>
            <Label className="text-badge text-faint">
              {m.loops_filter_2({}, { locale })}
              <div className="mt-1">
                <LoopReferenceInput
                  value={str(subscription.filter)}
                  onChange={next => update(index, { filter: next })}
                  suggestions={suggestions}
                  multiline
                  mono
                  cel
                  placeholder="event.payload.to_status == 'completed'"
                  ariaLabel={m.loops_subscription_value_filter({ value: index + 1 }, { locale })}
                  testId={`loop-watch-event-filter-${index}`}
                />
              </div>
            </Label>
          </div>
        </div>
      ))}
      <Button
        type="button"
        variant="quiet"
        size="sm"
        disabled={disabled}
        onClick={add}
        data-testid="loop-editor-watch-events-add"
      >
        <Plus aria-hidden="true" />
        {m.loops_add_subscription({}, { locale })}
      </Button>
    </div>
  );
}
