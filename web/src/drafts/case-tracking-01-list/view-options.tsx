/** View options of the list (S10): its order and its groups. A case has its own choices. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import {
  ChoiceSeparator,
  RadioChoice,
  ViewOptionsMenu,
} from "../case-tracking-shared/view-options-menu";
import type { GroupBy, SortBy } from "./query";
import type { CaseListModel } from "./use-case-list";

const SORTS = [
  { value: "attention", label: m.cases_sort_attention },
  { value: "updated", label: m.cases_sort_updated },
  { value: "opened", label: m.cases_sort_opened },
] as const;
const GROUPS = [
  { value: "none", label: m.cases_group_none },
  { value: "project", label: m.cases_group_project },
  { value: "agent", label: m.cases_group_agent },
  { value: "source", label: m.cases_group_source },
] as const;

export function ViewOptions({
  model,
  defaultOpen = false,
}: {
  model: CaseListModel;
  defaultOpen?: boolean;
}) {
  const locale = useLocale();
  const { choices, change, reset } = model;
  return (
    <ViewOptionsMenu defaultOpen={defaultOpen} reset={reset}>
      <RadioChoice<SortBy>
        items={SORTS}
        label={m.cases_sort_by({}, { locale })}
        onChange={sortBy => change({ sortBy })}
        value={choices.sortBy}
      />
      <ChoiceSeparator />
      <RadioChoice<GroupBy>
        items={GROUPS}
        label={m.cases_group_by({}, { locale })}
        onChange={groupBy => change({ groupBy })}
        value={choices.groupBy}
      />
    </ViewOptionsMenu>
  );
}
