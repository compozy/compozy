import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn, Collapsible, CollapsibleContent, CollapsibleTrigger } from "@compozy/ui";

import type { SkillSourceDiagnosticsView } from "../lib/skill-sources-view";

interface SettingsSkillSourceDiagnosticsProps {
  diagnostics: SkillSourceDiagnosticsView;
  testId: string;
}

/**
 * Why a root's scanned count and usable count differ, one daemon-reported field
 * per line. Closed by default — the root's own state word already tells the
 * short version; this is the long one for when it matters.
 */
export function SettingsSkillSourceDiagnostics({
  diagnostics,
  testId,
}: SettingsSkillSourceDiagnosticsProps) {
  const locale = useLocale();

  return (
    <Collapsible className="flex min-w-0 flex-col ps-5" data-testid={testId}>
      <CollapsibleTrigger
        className={cn(
          "group/skill-root-diag flex w-full items-center gap-1.5 py-1 text-left",
          "rounded-sm text-form-hint text-subtle",
          "focus-visible:shadow-focus-ring focus-visible:outline-none"
        )}
        type="button"
      >
        <ChevronDown
          aria-hidden="true"
          className={cn(
            "size-3 shrink-0 -rotate-90 text-faint",
            "transition-transform duration-base motion-reduce:transition-none in-[html[data-reduce-motion=true]]:transition-none group-data-panel-open/skill-root-diag:rotate-0"
          )}
        />
        {diagnostics.summary}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <dl className="flex flex-col gap-1 pt-0.5 pb-1.5 ps-4.5">
          {diagnostics.skipped.length > 0 ? (
            <DiagnosticRow
              label={m.settings_forms_skipped({}, { locale })}
              testId={`${testId}-skipped`}
            >
              {diagnostics.skipped.map(skip => (
                <p key={skip.path} title={skip.path}>
                  <code className="font-mono text-badge text-muted-foreground">{skip.name}</code>{" "}
                  {skip.sentence}
                </p>
              ))}
            </DiagnosticRow>
          ) : null}
          {diagnostics.collisions.length > 0 ? (
            <DiagnosticRow
              label={m.settings_forms_name_clash({}, { locale })}
              testId={`${testId}-collisions`}
            >
              {diagnostics.collisions.map(collision => (
                <p key={collision.qualifiedForm}>
                  <code className="font-mono text-badge text-muted-foreground">
                    {collision.name}
                  </code>{" "}
                  {m.settings_forms_also_exists_in({}, { locale })}
                  {collision.winner}
                  {m.settings_forms_that_copy_wins_this_one_stays_available_as({}, { locale })}{" "}
                  <code className="font-mono text-badge text-muted-foreground">
                    {collision.qualifiedForm}
                  </code>
                </p>
              ))}
            </DiagnosticRow>
          ) : null}
          {diagnostics.verification !== null ? (
            <DiagnosticRow
              label={m.settings_forms_checks({}, { locale })}
              testId={`${testId}-verification`}
            >
              <p>{diagnostics.verification}</p>
            </DiagnosticRow>
          ) : null}
        </dl>
      </CollapsibleContent>
    </Collapsible>
  );
}

function DiagnosticRow({
  label,
  children,
  testId,
}: {
  label: string;
  children: ReactNode;
  testId: string;
}) {
  return (
    <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5" data-testid={testId}>
      <dt className="eyebrow w-20 shrink-0 text-faint">{label}</dt>
      <dd className="flex min-w-0 grow basis-36 flex-col gap-0.5 text-form-hint wrap-anywhere text-muted-foreground">
        {children}
      </dd>
    </div>
  );
}
