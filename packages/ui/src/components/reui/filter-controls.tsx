import type * as React from "react";

import { AlertCircleIcon, CheckIcon, XIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "../dropdown-menu";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  InputGroupText,
} from "../input-group";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { FILTER_CHIP_ICON_CLASS, FILTER_CHIP_SEGMENT_CLASS } from "./filter-layout";
import type { FilterFieldConfig, FilterOperator } from "./filter-types";
import { useFilterContext, type FilterI18nConfig } from "./hooks/use-filter-context";
import { useFilterInput } from "./hooks/use-filter-input";

const INPUT_GROUP_SIZE_CLASS = {
  xs: "h-(--height-pill-group-segment-sm)!",
  sm: "h-button-sm!",
  default: "h-(--height-pill-group-segment-md)!",
  lg: "h-button-lg!",
} as const;

const INPUT_SIZE_CLASS = {
  xs: "h-(--height-pill-group-segment-sm)! text-micro",
  sm: "h-button-sm! text-form-label",
  default: "h-(--height-pill-group-segment-md)!",
  lg: "h-button-lg!",
} as const;

function FilterInput<T = unknown>({
  field,
  focusOnMount,
  onBlur,
  onKeyDown,
  className,
  ...props
}: React.InputHTMLAttributes<HTMLInputElement> & {
  className?: string;
  field?: FilterFieldConfig<T>;
  focusOnMount?: boolean;
}) {
  const {
    context,
    focusInputOnMount,
    handleKeyDown,
    isValid,
    validateFilterInputOnBlur,
    validationMessage,
  } = useFilterInput({
    field,
    focusOnMount,
    onBlur,
    onKeyDown,
    pattern: props.pattern,
  });
  const errorId = `${field?.key || "input"}-error`;
  const error = isValid ? null : validationMessage || null;

  return (
    <InputGroup className={cn("w-36", INPUT_GROUP_SIZE_CLASS[context.size], className)}>
      <FilterInputText text={field?.prefix} />
      <InputGroupInput
        ref={focusInputOnMount}
        aria-invalid={!isValid}
        aria-describedby={error ? errorId : undefined}
        onBlur={validateFilterInputOnBlur}
        onKeyDown={handleKeyDown}
        className={INPUT_SIZE_CLASS[context.size]}
        {...props}
      />
      {error ? <FilterInputError id={errorId} message={error} /> : null}
      <FilterInputText align="inline-end" text={field?.suffix} />
    </InputGroup>
  );
}

/** A filter input's prefix or suffix; nothing renders without text. */
function FilterInputText({ text, align }: { text: React.ReactNode; align?: "inline-end" }) {
  if (!text) return null;
  return (
    <InputGroupAddon align={align}>
      <InputGroupText>{text}</InputGroupText>
    </InputGroupAddon>
  );
}

/** The validation message of a filter input, behind an alert icon. */
function FilterInputError({ id, message }: { id: string; message: React.ReactNode }) {
  return (
    <InputGroupAddon align="inline-end">
      <Tooltip>
        <TooltipTrigger render={<InputGroupButton size="icon-xs" />}>
          <AlertCircleIcon className="size-3 text-destructive" />
        </TooltipTrigger>
        <TooltipContent>
          <p id={id}>{message}</p>
        </TooltipContent>
      </Tooltip>
    </InputGroupAddon>
  );
}

const REMOVE_BUTTON_SIZE = {
  xs: "icon-xs",
  sm: "icon-sm",
  default: "icon",
  lg: "icon-lg",
} as const;

interface FilterRemoveButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  icon?: React.ReactNode;
}

function FilterRemoveButton({ className, icon = <XIcon />, ...props }: FilterRemoveButtonProps) {
  const context = useFilterContext();

  return (
    <Button
      variant="neutral"
      size={REMOVE_BUTTON_SIZE[context.size]}
      className={cn(FILTER_CHIP_ICON_CLASS[context.size], className)}
      {...props}
    >
      {icon}
    </Button>
  );
}

const createOperatorsFromI18n = (i18n: FilterI18nConfig): Record<string, FilterOperator[]> => ({
  select: [
    { value: "is", label: i18n.operators.is },
    { value: "is_not", label: i18n.operators.isNot },
    { value: "empty", label: i18n.operators.empty },
    { value: "not_empty", label: i18n.operators.notEmpty },
  ],
  multiselect: [
    { value: "is_any_of", label: i18n.operators.isAnyOf },
    { value: "is_not_any_of", label: i18n.operators.isNotAnyOf },
    { value: "includes_all", label: i18n.operators.includesAll },
    { value: "excludes_all", label: i18n.operators.excludesAll },
    { value: "empty", label: i18n.operators.empty },
    { value: "not_empty", label: i18n.operators.notEmpty },
  ],
  text: [
    { value: "contains", label: i18n.operators.contains },
    { value: "not_contains", label: i18n.operators.notContains },
    { value: "starts_with", label: i18n.operators.startsWith },
    { value: "ends_with", label: i18n.operators.endsWith },
    { value: "is", label: i18n.operators.isExactly },
    { value: "empty", label: i18n.operators.empty },
    { value: "not_empty", label: i18n.operators.notEmpty },
  ],
  custom: [
    { value: "is", label: i18n.operators.is },
    { value: "after", label: i18n.operators.after },
    { value: "before", label: i18n.operators.before },
    { value: "between", label: i18n.operators.between },
    { value: "empty", label: i18n.operators.empty },
    { value: "not_empty", label: i18n.operators.notEmpty },
  ],
});

function getOperatorsForField<T>(
  field: FilterFieldConfig<T>,
  values: T[],
  i18n: FilterI18nConfig
): FilterOperator[] {
  if (field.operators) return field.operators;

  const operators = createOperatorsFromI18n(i18n);
  let fieldType = field.type || "select";
  if (fieldType === "select" && values.length > 1) fieldType = "multiselect";
  if (fieldType === "multiselect") return operators.multiselect;
  return operators[fieldType] || operators.select;
}

interface FilterOperatorDropdownProps<T = unknown> {
  field: FilterFieldConfig<T>;
  operator: string;
  values: T[];
  onChange: (operator: string) => void;
}

function FilterOperatorDropdown<T = unknown>({
  field,
  operator,
  values,
  onChange,
}: FilterOperatorDropdownProps<T>) {
  const context = useFilterContext();
  const operators = getOperatorsForField(field, values, context.i18n);
  const operatorLabel =
    operators.find(candidate => candidate.value === operator)?.label ||
    context.i18n.helpers.formatOperator(operator);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="neutral"
            size={context.size}
            className={cn(
              "text-muted-foreground hover:text-fg",
              FILTER_CHIP_SEGMENT_CLASS[context.size]
            )}
          >
            {operatorLabel}
          </Button>
        }
      />
      <DropdownMenuContent align="start" className="w-fit min-w-fit">
        {operators.map(candidate => (
          <DropdownMenuItem
            key={candidate.value}
            onClick={() => onChange(candidate.value)}
            className="flex items-center justify-between data-highlighted:bg-surface-2 data-highlighted:text-fg"
          >
            <span>{candidate.label}</span>
            <CheckIcon
              className={cn(
                "ms-auto text-fg",
                candidate.value === operator ? "opacity-100" : "opacity-0"
              )}
            />
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export { FilterInput, FilterOperatorDropdown, FilterRemoveButton };
