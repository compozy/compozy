/** Check first: what to read before each run, its fields, and a test that changes nothing. */
import { FlaskConical, RefreshCw, TriangleAlert } from "@compozy/ui/icons";

import { Button, cn, FieldDescription, PillGroup, Spinner, StateGlyph } from "@compozy/ui";

import { AutomationFormSection } from "@/systems/automation/components/automation-form/automation-form-section";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { CheckFields } from "./check-fields";
import { AUTOMATION_COPY, type CheckKind } from "./copy";
import { useCheckFirstSection, type CheckResult } from "./hooks/use-check-first-section";

export function CheckFirstSection({
  initialKind,
  initialResult,
  scriptChanged = false,
}: {
  initialKind: CheckKind;
  initialResult: CheckResult;
  scriptChanged?: boolean;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const check = useCheckFirstSection({
    kind: initialKind,
    result: initialResult,
    needsReview: scriptChanged,
  });
  return (
    <AutomationFormSection
      data-focus="check"
      data-testid="automation-form-check-first"
      description={t.checkHint}
      number={3}
      title={t.checkTitle}
    >
      <PillGroup
        aria-label={t.checkTitle}
        className="max-w-full flex-wrap"
        items={check.kinds.map(value => ({ value, label: t.kinds[value] }))}
        onChange={check.onKind}
        size="sm"
        value={check.kind}
      />
      {check.kind === "none" ? (
        <p className="text-small-body text-muted-foreground">{t.noCheck}</p>
      ) : (
        <>
          <div className="overflow-hidden rounded-lg bg-sunken">
            <CheckFields check={check} />
            <TestLine disabled={check.testDisabled} onTest={check.onTest} result={check.result} />
          </div>
          <FieldDescription>
            {check.kind === "extension" ? `${t.otherSettings} ` : null}
            {t.manual}
          </FieldDescription>
        </>
      )}
    </AutomationFormSection>
  );
}

/** The foot of the block: the button, and what the last test found. */
function TestLine({
  result,
  disabled,
  onTest,
}: {
  result: CheckResult;
  disabled: boolean;
  onTest: () => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const testing = result === "testing";
  return (
    <div className="border-t border-line-soft">
      <div className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-2 px-3.5 py-2.5">
        <div className="flex min-w-0 flex-1 items-center gap-2 text-small-body" role="status">
          {testing ? <Spinner className="size-3.5" /> : null}
          {result === "changed" ? <StateGlyph state="done" /> : null}
          {result === "quiet" ? <StateGlyph state="idle" /> : null}
          {result === "refused" ? (
            <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
          ) : null}
          <span
            className={cn(
              "min-w-0 text-pretty",
              result === "none" || testing ? "text-muted-foreground" : "text-fg"
            )}
          >
            {
              {
                none: t.testNote,
                testing: t.testing,
                changed: t.changed,
                quiet: t.quiet,
                refused: t.refused,
              }[result]
            }
          </span>
        </div>
        <Button
          disabled={disabled || testing}
          onClick={onTest}
          size="sm"
          type="button"
          variant="secondary"
        >
          {result === "none" ? (
            <FlaskConical aria-hidden="true" />
          ) : (
            <RefreshCw aria-hidden="true" />
          )}
          {t.test}
        </Button>
      </div>
      {result === "changed" ? (
        <ul className="divide-y divide-line-soft border-t border-line-soft">
          {t.items.map(item => (
            <li
              className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 px-3.5 py-2.5 text-small-body"
              key={item.title}
            >
              <span className="font-medium text-fg">{item.title}</span>
              <span className="text-muted-foreground">{item.line}</span>
            </li>
          ))}
        </ul>
      ) : null}
      {result === "refused" ? (
        <p className="border-t border-line-soft px-3.5 py-2.5 text-small-body text-muted-foreground">
          {t.refusedBody}
        </p>
      ) : null}
    </div>
  );
}
