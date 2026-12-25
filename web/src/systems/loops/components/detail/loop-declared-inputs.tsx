import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { TextCursorInput } from "@compozy/ui/icons";

import type { LoopInputSchema } from "../../types";
import { LoopRailSection } from "../loop-rail-section";
import { loopInputLabel } from "../../lib/loop-run-form";

interface LoopDeclaredInputsProps {
  inputs?: LoopInputSchema;
}

function formatDefault(value: unknown, locale = getLocale()): string | null {
  if (value === undefined || value === null) return null;
  if (typeof value === "string") return value === "" ? m.loops_empty({}, { locale }) : value;
  if (typeof value === "boolean" || typeof value === "number") return String(value);
  return JSON.stringify(value);
}

/**
 * Right-rail panel: the Loop's declared inputs in plain words. The input key stays
 * one hover away (`title`); the control on the run form already implies the type.
 */
export function LoopDeclaredInputs({ inputs }: LoopDeclaredInputsProps) {
  const locale = useLocale();

  const names = inputs ? Object.keys(inputs) : [];
  const required = names.filter(name => inputs?.[name]?.required).length;
  return (
    <LoopRailSection
      data-testid="loop-declared-inputs"
      defaultOpen
      gist={m.loops_required_required_count_optional(
        { required, count: names.length - required },
        { locale }
      )}
      icon={<TextCursorInput aria-hidden="true" className="size-3.5" />}
      title={m.loops_inputs({}, { locale })}
    >
      <div className="flex flex-col">
        {names.length === 0 ? (
          <p className="px-4 py-3 text-form-hint text-subtle">
            {m.loops_no_inputs_needed({}, { locale })}
          </p>
        ) : (
          names.map(name => {
            const field = inputs?.[name];
            const defaultLabel = formatDefault(field?.default, locale);
            return (
              <div key={name} className="border-t border-line-soft px-4 py-2.5 first:border-t-0">
                <div className="flex items-center gap-1.5">
                  <span className="text-form-label text-fg-strong" title={name}>
                    {loopInputLabel(name, field)}
                  </span>
                  {field?.required ? (
                    <span
                      className="font-semibold text-muted-foreground"
                      aria-label={m.loops_required({}, { locale })}
                    >
                      *
                    </span>
                  ) : null}
                </div>
                {field?.description ? (
                  <p className="mt-1 text-form-hint leading-snug text-subtle">
                    {field.description}
                  </p>
                ) : null}
                {defaultLabel ? (
                  <p className="mt-1 text-form-hint text-subtle">
                    {m.loops_default_2({}, { locale })} {defaultLabel}
                  </p>
                ) : null}
              </div>
            );
          })
        )}
      </div>
    </LoopRailSection>
  );
}
