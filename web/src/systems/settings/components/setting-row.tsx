import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { mergeProps } from "@base-ui/react/merge-props";
import { useRender } from "@base-ui/react/use-render";
import { ChevronRight } from "@compozy/ui/icons";
import { useId, type ComponentProps, type ReactNode } from "react";

import {
  cn,
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldHeader,
  FieldLabel,
  HelpTip,
} from "@compozy/ui";
import { associateSettingsControl } from "../lib/control-association";

export interface SettingRowProps {
  /** Plain-language decision name (13px/500). */
  label: ReactNode;
  /** The consequence sentence — what this does to the user's work (≤52ch). */
  description?: ReactNode;
  /**
   * Explanation, moved into a `HelpTip` beside the label. Use `description`
   * only for what the runtime will do with the value.
   */
  help?: ReactNode;
  /** Accessible help-button name when the visible label contains markup. */
  helpLabel?: string;
  error?: ReactNode;
  /** Single control, right-aligned. Labelled via aria association automatically. */
  control?: ReactNode;
  className?: string;
  "data-testid"?: string;
}

function settingRowIds(testId: string | undefined, fallbackId: string) {
  const baseId = testId?.trim().replace(/[^a-zA-Z0-9_-]+/g, "-") || `setting-row-${fallbackId}`;
  return {
    baseId,
    labelId: `${baseId}-label`,
  };
}

/**
 * One row = one decision (settings design system §05). Label + consequence
 * left, one control right, 54px minimum, hairline separators inside a
 * panelbox. Jargon chips are banned here — provenance lives in Advanced.
 */
export function SettingRow({
  label,
  description,
  help,
  helpLabel,
  error,
  control,
  className,
  "data-testid": testId,
}: SettingRowProps) {
  const locale = useLocale();

  const fallbackId = useId().replace(/:/g, "");
  const { baseId, labelId } = settingRowIds(testId, fallbackId);
  const descriptionId = description ? `${baseId}-description` : undefined;
  const errorId = error ? `${baseId}-error` : undefined;
  const { control: renderedControl, labelHtmlFor } = associateSettingsControl({
    control,
    controlId: `${baseId}-control`,
    labelId,
    descriptionId,
    errorId,
  });

  const LabelTag = labelHtmlFor ? "label" : "span";

  return (
    <div
      className={cn(
        "flex min-h-setting-row min-w-0 flex-wrap items-center justify-between gap-x-5 gap-y-2 border-t border-line-soft px-4 py-3 first:border-t-0",
        className
      )}
      data-slot="setting-row"
      data-testid={testId}
    >
      <div className="min-w-[min(100%,--spacing(40))] flex-1">
        <FieldHeader>
          <LabelTag
            className="min-w-0 text-body font-medium wrap-anywhere text-fg"
            htmlFor={labelHtmlFor}
            id={labelId}
          >
            {label}
          </LabelTag>
          {help ? (
            <HelpTip label={helpLabel ?? helpTriggerLabel(label, locale)}>{help}</HelpTip>
          ) : null}
        </FieldHeader>
        {description ? (
          <div
            className="mt-0.5 max-w-setting-description text-form-label leading-normal wrap-anywhere text-pretty text-muted-foreground"
            id={descriptionId}
          >
            {description}
          </div>
        ) : null}
        {error ? (
          <p
            className="mt-1 text-form-hint leading-normal wrap-anywhere text-destructive"
            id={errorId}
            role="alert"
          >
            {error}
          </p>
        ) : null}
      </div>
      {renderedControl ? (
        <div
          className={cn(
            "flex min-w-0 max-w-full flex-wrap items-center gap-2 [&>*]:max-w-full",
            Boolean(description || error) && "has-data-[slot=switch]:self-start"
          )}
        >
          {renderedControl}
        </div>
      ) : null}
    </div>
  );
}

/**
 * Modal/dialog form of SettingRow — a stacked `Field` with no chrome of its own.
 *
 * Rules and vertical rhythm belong to the enclosing `FormSection`; this row drew
 * its own hairlines and a `text-sm`/`text-xs` type fork, which stacked a second
 * rule system inside every settings modal.
 */
export function ModalSettingRow({
  label,
  description,
  help,
  helpLabel,
  error,
  control,
  className,
  "data-testid": testId,
}: SettingRowProps) {
  const locale = useLocale();

  const fallbackId = useId().replace(/:/g, "");
  const { baseId, labelId } = settingRowIds(testId, fallbackId);
  const descriptionId = description ? `${baseId}-description` : undefined;
  const errorId = error ? `${baseId}-error` : undefined;
  const { control: renderedControl, labelHtmlFor } = associateSettingsControl({
    control,
    controlId: `${baseId}-control`,
    labelId,
    descriptionId,
    errorId,
  });

  return (
    <Field className={className} data-testid={testId} orientation="vertical">
      <FieldContent className="min-w-0 gap-1.5">
        <FieldHeader>
          <FieldLabel
            data-testid={testId ? `${testId}-label` : undefined}
            htmlFor={labelHtmlFor}
            id={labelId}
          >
            {label}
          </FieldLabel>
          {help ? (
            <HelpTip label={helpLabel ?? helpTriggerLabel(label, locale)}>{help}</HelpTip>
          ) : null}
        </FieldHeader>
        {description ? <FieldDescription id={descriptionId}>{description}</FieldDescription> : null}
      </FieldContent>
      <div className="flex w-full min-w-0 max-w-full flex-wrap items-center gap-3 [&_input]:max-w-full [&_select]:max-w-full">
        {renderedControl}
      </div>
      {error ? <FieldError id={errorId}>{error}</FieldError> : null}
    </Field>
  );
}

/** Names the help trigger after its row when the label is plain text. */
function helpTriggerLabel(label: ReactNode, locale: Locale = getLocale()) {
  return typeof label === "string"
    ? m.settings_forms_about_value({ value: String(label.toLowerCase()) }, { locale })
    : m.settings_forms_more_information({}, { locale });
}

interface SettingNavigationRowContentProps {
  label: ReactNode;
  description?: ReactNode;
  /** Optional trailing value before the chevron. */
  value?: ReactNode;
}

export type SettingLinkRowProps = Omit<useRender.ComponentProps<"a">, "children"> &
  SettingNavigationRowContentProps;

/**
 * Row that leads somewhere else — a sheet, a top-level route, a marketplace.
 * The caller supplies its router-aware anchor through `render`; this component
 * owns only the stable presentation and semantics of the row.
 */
export function SettingLinkRow({
  label,
  description,
  value,
  className,
  render,
  ...props
}: SettingLinkRowProps) {
  return useRender({
    defaultTagName: "a",
    props: mergeProps<"a">(
      {
        className: cn(
          "flex min-h-setting-row w-full items-center justify-between gap-5 border-t border-line-soft px-4 py-3 text-start first:rounded-t-lg first:border-t-0 last:rounded-b-lg",
          "cursor-pointer transition-colors duration-fast hover:bg-surface-2 focus-visible:bg-surface-2 motion-reduce:transition-none",
          "focus-visible:outline-none focus-visible:shadow-focus-inset",
          className
        ),
        children: (
          <>
            <span className="min-w-0 flex-1">
              <span className="flex items-center gap-1.5 text-body font-medium text-fg">
                {label}
              </span>
              {description ? (
                <span className="mt-0.5 block max-w-setting-description text-form-label leading-normal wrap-anywhere text-pretty text-muted-foreground">
                  {description}
                </span>
              ) : null}
            </span>
            <span className="flex min-w-0 max-w-1/2 items-center gap-2 wrap-anywhere">
              {value}
              <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            </span>
          </>
        ),
      },
      props
    ),
    render,
    state: {
      slot: "setting-link-row",
    },
  });
}

export interface SettingActionRowProps
  extends Omit<ComponentProps<"button">, "children" | "value">, SettingNavigationRowContentProps {}

/** Row that performs an in-place action, such as opening a settings sheet. */
export function SettingActionRow({
  label,
  description,
  value,
  className,
  ...props
}: SettingActionRowProps) {
  return (
    <button
      className={cn(
        "flex min-h-setting-row w-full items-center justify-between gap-5 border-t border-line-soft px-4 py-3 text-start first:rounded-t-lg first:border-t-0 last:rounded-b-lg",
        "cursor-pointer transition-colors duration-fast hover:bg-surface-2 focus-visible:bg-surface-2 motion-reduce:transition-none",
        "focus-visible:outline-none focus-visible:shadow-focus-inset",
        className
      )}
      data-slot="setting-action-row"
      type="button"
      {...props}
    >
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5 text-body font-medium text-fg">{label}</span>
        {description ? (
          <span className="mt-0.5 block max-w-setting-description text-form-label leading-normal wrap-anywhere text-pretty text-muted-foreground">
            {description}
          </span>
        ) : null}
      </span>
      <span className="flex min-w-0 max-w-1/2 items-center gap-2 wrap-anywhere">
        {value}
        <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
      </span>
    </button>
  );
}

/** Mono read-only value voice for facts the daemon owns. */
export function SettingValue({ mono = false, children }: { mono?: boolean; children: ReactNode }) {
  return (
    <span
      className={cn(
        "min-w-0 text-small-body font-medium wrap-anywhere text-fg",
        mono && "font-mono text-eyebrow font-normal text-muted-foreground"
      )}
    >
      {children}
    </span>
  );
}
