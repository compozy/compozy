import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Input } from "@compozy/ui";

import { humanizeLoopNodeId } from "../../lib/loop-node-labels";
import type { LoopConfigCheckDescriptor, LoopConfigCheckState } from "../../lib/loop-config-checks";
import { LoopConfigureSwitchRow } from "./loop-configure-switch-row";

interface LoopConfigureChecksProps {
  descriptors: LoopConfigCheckDescriptor[];
  states: Record<string, LoopConfigCheckState>;
  disabled?: boolean;
  onToggle: (id: string, enabled: boolean) => void;
  onCommandChange: (id: string, command: string) => void;
}

export function LoopConfigureChecks({
  descriptors,
  states,
  disabled = false,
  onToggle,
  onCommandChange,
}: LoopConfigureChecksProps) {
  const locale = useLocale();

  if (descriptors.length === 0) {
    return (
      <p
        className="rounded-lg bg-sunken px-4 py-3 text-form-hint text-subtle"
        data-testid="loop-configure-checks-empty"
      >
        {m.loops_this_loop_has_no_checks_to_turn_on({}, { locale })}
      </p>
    );
  }
  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg bg-sunken"
      data-testid="loop-configure-checks"
    >
      {descriptors.map(descriptor => {
        const state = states[descriptor.id] ?? { enabled: true, command: "" };
        const commandDisabled = disabled || !state.enabled;
        return (
          <LoopConfigureSwitchRow
            key={descriptor.id}
            testId={`loop-configure-check-${descriptor.id}`}
            title={humanizeLoopNodeId(descriptor.id)}
            description={descriptor.method || undefined}
            checked={state.enabled}
            disabled={descriptor.locked || disabled}
            lockedHint={
              descriptor.locked
                ? m.loops_built_into_this_loop_edit_its_steps_to({}, { locale })
                : undefined
            }
            onCheckedChange={next => onToggle(descriptor.id, next)}
          >
            {descriptor.isCommand ? (
              <Input
                type="text"
                data-testid={`loop-configure-command-${descriptor.id}`}
                className="font-mono text-form-input"
                placeholder={descriptor.declaredCommand || m.loops_command({}, { locale })}
                value={state.command}
                disabled={commandDisabled}
                onChange={event => onCommandChange(descriptor.id, event.target.value)}
                aria-label={m.loops_id_command({ id: descriptor.id }, { locale })}
              />
            ) : null}
          </LoopConfigureSwitchRow>
        );
      })}
    </div>
  );
}
