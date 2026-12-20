import * as m from "@compozy/i18n/messages/ui";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type React from "react";
import { createContext, use } from "react";

export interface FilterI18nConfig {
  addFilter: string;
  searchFields: string;
  noFieldsFound: string;
  noResultsFound: string;
  select: string;
  true: string;
  false: string;
  min: string;
  max: string;
  to: string;
  typeAndPressEnter: string;
  selected: string;
  selectedCount: string;
  percent: string;
  defaultCurrency: string;
  defaultColor: string;
  addFilterTitle: string;
  operators: {
    is: string;
    isNot: string;
    isAnyOf: string;
    isNotAnyOf: string;
    includesAll: string;
    excludesAll: string;
    before: string;
    after: string;
    between: string;
    notBetween: string;
    contains: string;
    notContains: string;
    startsWith: string;
    endsWith: string;
    isExactly: string;
    equals: string;
    notEquals: string;
    greaterThan: string;
    lessThan: string;
    overlaps: string;
    includes: string;
    excludes: string;
    includesAllOf: string;
    includesAnyOf: string;
    empty: string;
    notEmpty: string;
  };
  placeholders: {
    enterField: (fieldType: string) => string;
    selectField: string;
    searchField: (fieldName: string) => string;
    enterKey: string;
    enterValue: string;
  };
  helpers: {
    formatOperator: (operator: string) => string;
  };
  validation: {
    invalidEmail: string;
    invalidUrl: string;
    invalidTel: string;
    invalid: string;
  };
}

export function defaultFilterLabels(locale: Locale): FilterI18nConfig {
  return {
    addFilter: m.ui_filter({}, { locale }),
    searchFields: m.ui_filter_2({}, { locale }),
    noFieldsFound: m.ui_no_filters_found({}, { locale }),
    noResultsFound: m.ui_no_results_found({}, { locale }),
    select: m.ui_select({}, { locale }),
    true: m.ui_true({}, { locale }),
    false: m.ui_false({}, { locale }),
    min: m.ui_min({}, { locale }),
    max: m.ui_max({}, { locale }),
    to: m.ui_to({}, { locale }),
    typeAndPressEnter: m.ui_type_and_press_enter_to_add_tag({}, { locale }),
    selected: m.ui_selected({}, { locale }),
    selectedCount: m.ui_selected({}, { locale }),
    percent: "%",
    defaultCurrency: "$",
    defaultColor: "#000000",
    addFilterTitle: m.ui_add_filter({}, { locale }),
    operators: {
      is: m.ui_is({}, { locale }),
      isNot: m.ui_is_not({}, { locale }),
      isAnyOf: m.ui_is_any_of({}, { locale }),
      isNotAnyOf: m.ui_is_not_any_of({}, { locale }),
      includesAll: m.ui_includes_all({}, { locale }),
      excludesAll: m.ui_excludes_all({}, { locale }),
      before: m.ui_before({}, { locale }),
      after: m.ui_after({}, { locale }),
      between: m.ui_between({}, { locale }),
      notBetween: m.ui_not_between({}, { locale }),
      contains: m.ui_contains({}, { locale }),
      notContains: m.ui_does_not_contain({}, { locale }),
      startsWith: m.ui_starts_with({}, { locale }),
      endsWith: m.ui_ends_with({}, { locale }),
      isExactly: m.ui_is_exactly({}, { locale }),
      equals: m.ui_equals({}, { locale }),
      notEquals: m.ui_not_equals({}, { locale }),
      greaterThan: m.ui_greater_than({}, { locale }),
      lessThan: m.ui_less_than({}, { locale }),
      overlaps: m.ui_overlaps({}, { locale }),
      includes: m.ui_includes({}, { locale }),
      excludes: m.ui_excludes({}, { locale }),
      includesAllOf: m.ui_includes_all_of({}, { locale }),
      includesAnyOf: m.ui_includes_any_of({}, { locale }),
      empty: m.ui_is_empty({}, { locale }),
      notEmpty: m.ui_is_not_empty({}, { locale }),
    },
    placeholders: {
      enterField: (fieldType: string) => m.ui_enter({ fieldType }, { locale }),
      selectField: m.ui_select({}, { locale }),
      searchField: (fieldName: string) =>
        m.ui_search({ fieldName: fieldName.toLowerCase() }, { locale }),
      enterKey: m.ui_enter_key({}, { locale }),
      enterValue: m.ui_enter_value({}, { locale }),
    },
    helpers: {
      formatOperator: (operator: string) => operator.replace(/_/g, " "),
    },
    validation: {
      invalidEmail: m.ui_invalid_email_format({}, { locale }),
      invalidUrl: m.ui_invalid_url_format({}, { locale }),
      invalidTel: m.ui_invalid_phone_format({}, { locale }),
      invalid: m.ui_invalid_input_format({}, { locale }),
    },
  };
}

export interface FilterContextValue {
  variant: "solid" | "default";
  size: "xs" | "sm" | "default" | "lg";
  radius: "default" | "full";
  i18n: FilterI18nConfig;
  className?: string;
  trigger?: React.ReactNode;
  allowMultiple?: boolean;
}

export const FilterContext = createContext<FilterContextValue | null>(null);

export function useFilterContext(): FilterContextValue {
  const value = use(FilterContext);
  const locale = useLocale();
  return (
    value ?? {
      variant: "default",
      size: "default",
      radius: "default",
      i18n: defaultFilterLabels(locale),
      allowMultiple: true,
    }
  );
}

export function scheduleFilterDomSync(callback: () => void) {
  if (typeof window === "undefined") return;
  window.requestAnimationFrame(callback);
}

export function scrollFilterOptionIntoView(baseId: string, index: number) {
  if (index < 0) return;
  scheduleFilterDomSync(() => {
    document.getElementById(`${baseId}-item-${index}`)?.scrollIntoView({ block: "nearest" });
  });
}
