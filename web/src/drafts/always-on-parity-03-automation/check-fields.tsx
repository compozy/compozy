/** The fields of each kind of check, and the switch for the first run. */
import { TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  Switch,
  Textarea,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { AUTOMATION_COPY } from "./copy";
import type { CheckFirst } from "./hooks/use-check-first-section";

export function CheckFields({ check }: { check: CheckFirst }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <div className="flex flex-col gap-4 p-3.5">
      <KindFields check={check} />
      <SwitchLine
        checked={check.first}
        hint={t.firstHint}
        id="check-first-run"
        label={t.first}
        onChange={check.onFirst}
      />
    </div>
  );
}

function KindFields({ check }: { check: CheckFirst }) {
  switch (check.kind) {
    case "script":
      return <ScriptFields changed={check.needsReview} onReviewed={check.onReviewed} />;
    case "http":
      return <AddressFields address={check.address} onAddress={check.onAddress} />;
    case "file":
      return <FileFields />;
    case "mcp":
      return <ToolFields onReadOnly={check.onReadOnly} readOnly={check.readOnly} />;
    case "extension":
      return <ExtensionFields />;
    default:
      return null;
  }
}

function FileFields() {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <Field>
      <FieldLabel htmlFor="check-path">{t.path}</FieldLabel>
      <Input
        className="font-mono text-form-label"
        defaultValue="reports/shipping/*.csv"
        id="check-path"
      />
      <FieldDescription>{t.pathHint}</FieldDescription>
    </Field>
  );
}

function ExtensionFields() {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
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
