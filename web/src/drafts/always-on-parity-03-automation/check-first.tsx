/** Check first: what to read before each run, its fields, and a test that changes nothing. */
import { FlaskConical, RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { useEffect, useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  cn,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  PillGroup,
  Spinner,
  StateGlyph,
  Switch,
  Textarea,
} from "@compozy/ui";

import { AutomationFormSection } from "@/systems/automation/components/automation-form/automation-form-section";

import { useDraftCopy } from "../always-on-parity-shared/locale";
import { AUTOMATION_COPY, type CheckKind } from "./copy";

export type CheckResult = "none" | "testing" | "changed" | "quiet" | "refused";

const KINDS: readonly CheckKind[] = ["none", "script", "http", "file", "mcp"];

const ADDRESS = "https://status.fastparcel.example/v2/shipments.json?client=northwind";
const PRIVATE_ADDRESS = "https://10.20.4.18/shipments.json";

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
  const [kind, setKind] = useState(initialKind);
  const [result, setResult] = useState(initialResult);
  const [needsReview, setNeedsReview] = useState(scriptChanged);
  const [address, setAddress] = useState(initialResult === "refused" ? PRIVATE_ADDRESS : ADDRESS);
  const [readOnly, setReadOnly] = useState(true);
  const [first, setFirst] = useState(false);
  /** Nobody can add the check of an extension here. A job that has one keeps it. */
  const kinds = initialKind === "extension" ? [...KINDS, initialKind] : KINDS;

  useEffect(() => {
    if (result !== "testing") return;
    const done =
      kind === "extension"
        ? "quiet"
        : address.includes("//10.") && kind === "http"
          ? "refused"
          : "changed";
    const timer = window.setTimeout(() => setResult(done), 1400);
    return () => window.clearTimeout(timer);
  }, [result, address, kind]);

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
        items={kinds.map(value => ({ value, label: t.kinds[value] }))}
        onChange={next => {
          setKind(next);
          setResult("none");
        }}
        size="sm"
        value={kind}
      />
      {kind === "none" ? (
        <p className="text-small-body text-muted-foreground">{t.noCheck}</p>
      ) : (
        <div className="overflow-hidden rounded-lg bg-sunken">
          <div className="flex flex-col gap-4 p-3.5">
            {kind === "script" ? (
              <ScriptFields changed={needsReview} onReviewed={() => setNeedsReview(false)} />
            ) : null}
            {kind === "http" ? <AddressFields address={address} onAddress={setAddress} /> : null}
            {kind === "file" ? (
              <Field>
                <FieldLabel htmlFor="check-path">{t.path}</FieldLabel>
                <Input
                  className="font-mono text-form-label"
                  defaultValue="reports/shipping/*.csv"
                  id="check-path"
                />
                <FieldDescription>{t.pathHint}</FieldDescription>
              </Field>
            ) : null}
            {kind === "mcp" ? <ToolFields onReadOnly={setReadOnly} readOnly={readOnly} /> : null}
            {kind === "extension" ? (
              <Field>
                <FieldLabel htmlFor="check-extension">{t.extensionCheck}</FieldLabel>
                <Input
                  aria-describedby="check-extension-hint"
                  id="check-extension"
                  readOnly
                  value="parcel-tools: late_shipments"
                />
                <FieldDescription id="check-extension-hint">{t.extensionStays}</FieldDescription>
              </Field>
            ) : null}
            <SwitchLine
              checked={first}
              hint={t.firstHint}
              id="check-first-run"
              label={t.first}
              onChange={setFirst}
            />
          </div>
          <TestLine
            disabled={(kind === "script" && needsReview) || (kind === "mcp" && !readOnly)}
            onTest={() => setResult("testing")}
            result={result}
          />
        </div>
      )}
      {kind === "none" ? null : (
        <FieldDescription>
          {kind === "extension" ? `${t.otherSettings} ` : null}
          {t.manual}
        </FieldDescription>
      )}
    </AutomationFormSection>
  );
}

function SwitchLine({
  id,
  label,
  hint,
  checked,
  onChange,
}: {
  id: string;
  label: string;
  hint: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="min-w-0">
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <FieldDescription id={`${id}-hint`}>{hint}</FieldDescription>
      </div>
      <Switch
        aria-describedby={`${id}-hint`}
        checked={checked}
        id={id}
        onCheckedChange={onChange}
        size="sm"
      />
    </div>
  );
}

function ScriptFields({ changed, onReviewed }: { changed: boolean; onReviewed: () => void }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <>
      <Field>
        <FieldLabel htmlFor="check-script">{t.script}</FieldLabel>
        <NativeSelect className="w-full" defaultValue="late-orders.sh" id="check-script">
          <NativeSelectOption value="late-orders.sh">late-orders.sh</NativeSelectOption>
          <NativeSelectOption value="stock-level.ts">stock-level.ts</NativeSelectOption>
          <NativeSelectOption value="tax-table-portugal.py">
            tax-table-portugal.py
          </NativeSelectOption>
        </NativeSelect>
        <FieldDescription>
          {changed ? (
            <>
              {t.scriptPlace}{" "}
              <code className="font-mono text-mono-id wrap-anywhere">
                .compozy/automation/prechecks
              </code>
            </>
          ) : (
            t.scriptApproved
          )}
        </FieldDescription>
      </Field>
      {changed ? (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{t.scriptChanged}</AlertTitle>
          <AlertDescription>{t.scriptChangedBody}</AlertDescription>
          <AlertActions>
            <Button onClick={onReviewed} size="xs" type="button" variant="secondary">
              {t.review}
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
    </>
  );
}

function AddressFields({
  address,
  onAddress,
}: {
  address: string;
  onAddress: (address: string) => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <div className="grid grid-cols-1 gap-3 @lg/automation:grid-cols-[minmax(0,1fr)_12rem]">
      <Field>
        <FieldLabel htmlFor="check-address">{t.address}</FieldLabel>
        <Input
          className="font-mono text-form-label"
          id="check-address"
          onChange={event => onAddress(event.target.value)}
          value={address}
        />
        <FieldDescription>{t.addressHint}</FieldDescription>
      </Field>
      <Field>
        <FieldLabel htmlFor="check-secret">{t.secret}</FieldLabel>
        <NativeSelect className="w-full" defaultValue="parcel-key" id="check-secret">
          <NativeSelectOption value="">{t.noSecret}</NativeSelectOption>
          <NativeSelectOption value="parcel-key">fastparcel-key</NativeSelectOption>
        </NativeSelect>
      </Field>
    </div>
  );
}

function ToolFields({
  readOnly,
  onReadOnly,
}: {
  readOnly: boolean;
  onReadOnly: (readOnly: boolean) => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <>
      <Field>
        <FieldLabel htmlFor="check-tool">{t.tool}</FieldLabel>
        <NativeSelect className="w-full" defaultValue="search" id="check-tool">
          <NativeSelectOption value="search">Gmail: search_threads</NativeSelectOption>
          <NativeSelectOption value="issues">Sentry: search_issues</NativeSelectOption>
        </NativeSelect>
      </Field>
      <Field>
        <FieldLabel htmlFor="check-args">{t.args}</FieldLabel>
        <Textarea
          className="min-h-16 font-mono text-form-label"
          defaultValue={'{ "query": "label:shipping is:unread" }'}
          id="check-args"
        />
      </Field>
      <SwitchLine
        checked={readOnly}
        hint={t.readOnlyHint}
        id="check-read-only"
        label={t.readOnly}
        onChange={onReadOnly}
      />
    </>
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
