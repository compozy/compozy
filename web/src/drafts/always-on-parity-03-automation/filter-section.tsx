/** Only if: rows with a field, an operator and a value, and the latest event under them. */
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Check, FileText, Plus, TriangleAlert, X } from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";

import {
  Button,
  Input,
  MetadataList,
  NativeSelect,
  NativeSelectOption,
  Pill,
  Skeleton,
  Spinner,
} from "@compozy/ui";

import { AutomationFormSection } from "@/systems/automation/components/automation-form/automation-form-section";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { AUTOMATION_COPY, type FilterOp } from "./copy";
import { rowMatches, TEMPLATES, valueLabel, type FilterRow, type TemplateId } from "./filter-rules";

export function FilterSection({
  template,
  rows,
  sampleLoading,
  onRows,
}: {
  template: TemplateId;
  rows: readonly FilterRow[];
  sampleLoading: boolean;
  onRows: (rows: FilterRow[]) => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const { fields, sample } = TEMPLATES[template];
  const patch = (id: string, next: Partial<FilterRow>) =>
    onRows(rows.map(row => (row.id === id ? { ...row, ...next } : row)));
  const add = () => {
    const used = new Set(rows.map(row => row.field));
    const field = fields.find(name => !used.has(name)) ?? fields[0]!;
    onRows([...rows, { id: `row-${Date.now()}`, field, op: "contains", value: "" }]);
  };

  return (
    <AutomationFormSection
      data-focus="filter"
      description={t.filterHint}
      number={3}
      title={m.automation_only_if({}, { locale })}
    >
      {rows.length > 0 ? (
        <div className="flex flex-col gap-2">
          {rows.map(row => (
            <FilterRowFields
              key={row.id}
              onPatch={next => patch(row.id, next)}
              onRemove={() => onRows(rows.filter(item => item.id !== row.id))}
              row={row}
              template={template}
            />
          ))}
        </div>
      ) : null}
      <Button className="self-start" onClick={add} size="xs" type="button" variant="ghost">
        <Plus aria-hidden="true" />
        {t.addRow}
      </Button>
      <SampleEvent loading={sampleLoading} rows={rows} sample={sample} template={template} />
    </AutomationFormSection>
  );
}

function FilterRowFields({
  row,
  template,
  onPatch,
  onRemove,
}: {
  row: FilterRow;
  template: TemplateId;
  onPatch: (next: Partial<FilterRow>) => void;
  onRemove: () => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const { fields, values } = TEMPLATES[template];
  const listed = values[row.field];
  return (
    <div className="@container/condition">
      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-2 @md/condition:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.6fr)_auto]">
        <NativeSelect
          aria-label={t.field}
          className="w-full"
          onChange={event => onPatch({ field: event.target.value, value: "" })}
          value={row.field}
        >
          {fields.map(field => (
            <NativeSelectOption key={field} value={field}>
              {t.fields[field]}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect
          aria-label={t.operator}
          className="w-full"
          onChange={event => {
            const op = event.target.value as FilterOp;
            onPatch(op === "exists" ? { op, value: "true" } : { op });
          }}
          value={row.op}
        >
          {(Object.keys(t.ops) as FilterOp[]).map(op => (
            <NativeSelectOption key={op} value={op}>
              {t.ops[op]}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <div className="min-w-0 @max-md/condition:col-span-2 @max-md/condition:row-start-2">
          {row.op === "exists" ? (
            <NativeSelect
              aria-label={t.value}
              className="w-full"
              onChange={event => onPatch({ value: event.target.value })}
              value={row.value}
            >
              <NativeSelectOption value="true">{t.yes}</NativeSelectOption>
              <NativeSelectOption value="false">{t.no}</NativeSelectOption>
            </NativeSelect>
          ) : listed && row.op !== "in" ? (
            <NativeSelect
              aria-label={t.value}
              className="w-full"
              onChange={event => onPatch({ value: event.target.value })}
              value={row.value}
            >
              {row.value === "" ? (
                <NativeSelectOption disabled value="">
                  {t.value}
                </NativeSelectOption>
              ) : null}
              {listed.map(value => (
                <NativeSelectOption key={value} value={value}>
                  {valueLabel(t, row.field, value)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          ) : (
            <Input
              aria-label={t.value}
              onChange={event => onPatch({ value: event.target.value })}
              placeholder={t.value}
              value={row.value}
            />
          )}
        </div>
        <Button
          aria-label={t.removeRow}
          className="@max-md/condition:col-start-3 @max-md/condition:row-start-1"
          onClick={onRemove}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <X aria-hidden="true" />
        </Button>
      </div>
    </div>
  );
}

/** The latest event of the source, with the row that stops it. */
function SampleEvent({
  template,
  rows,
  sample,
  loading,
}: {
  template: TemplateId;
  rows: readonly FilterRow[];
  sample: Readonly<Record<string, string>>;
  loading: boolean;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const failing = rows.filter(row => !rowMatches(row, sample));
  const failed = new Set(failing.map(row => row.field));
  const Icon = template === "file" ? FileText : GithubLogo;
  const shown = Object.entries(sample).filter(([field]) => field !== "url");
  return (
    <section
      aria-busy={loading || undefined}
      className="overflow-hidden rounded-lg bg-sunken"
      data-testid="trigger-sample"
    >
      <header className="flex min-h-11 items-center gap-2 border-b border-line-soft px-3.5">
        <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <span className="min-w-0 flex-1 text-small-body font-medium text-fg">
          {template === "file" ? t.sample : t.sampleIssue}
        </span>
        {loading ? (
          <span className="flex items-center gap-1.5 text-eyebrow text-subtle">
            <Spinner className="size-3" />
            {t.sampleLoading}
          </span>
        ) : (
          <Pill tone={failing.length > 0 ? "neutral" : "success"}>
            {failing.length > 0 ? <X aria-hidden="true" /> : <Check aria-hidden="true" />}
            {failing.length > 0 ? t.sampleNo : t.sampleYes}
          </Pill>
        )}
      </header>
      <MetadataList className="px-3.5 py-3">
        {shown.map(([field, value], index) => (
          <MetadataList.Row key={field} label={t.fields[field]}>
            {loading ? (
              <span className="flex h-5 items-center">
                <Skeleton className="h-3.5" style={{ width: `${[72, 34, 28, 16][index % 4]}%` }} />
              </span>
            ) : (
              <span className={failed.has(field) ? "text-warning" : "text-fg"}>
                {valueLabel(t, field, value)}
                {failed.has(field) ? (
                  <span className="ms-2 inline-flex items-center gap-1 text-eyebrow">
                    <TriangleAlert aria-hidden="true" className="size-3" />
                    {t.sampleFails(t.fields[field] ?? field)}
                  </span>
                ) : null}
              </span>
            )}
          </MetadataList.Row>
        ))}
      </MetadataList>
    </section>
  );
}
