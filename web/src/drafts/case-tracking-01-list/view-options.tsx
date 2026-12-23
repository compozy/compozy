/** View options (S10): the menu of the session list, with the choices of the cases. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { RotateCcw, Settings2 } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@compozy/ui";

import type { GroupBy, SortBy } from "./query";
import type { CaseListModel, Noise } from "./use-case-list";

const CHOICE = "text-muted-foreground data-checked:font-medium data-checked:text-fg";
const DIVIDER = "my-1.5 bg-line";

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
const ATTEMPTS = [
  { value: "collapsed", label: m.cases_groups_collapsed },
  { value: "expanded", label: m.cases_groups_expanded },
] as const;
const NOISE = [
  { value: "quiet", label: m.cases_noise_quiet },
  { value: "repeated", label: m.cases_noise_repeated },
] as const;

function Choice<T extends string>({
  label,
  value,
  items,
  onChange,
}: {
  label: string;
  value: T;
  items: readonly { value: T; label: typeof m.cases_group_none }[];
  onChange: (value: T) => void;
}) {
  const locale = useLocale();
  return (
    <DropdownMenuRadioGroup onValueChange={next => onChange(next as T)} value={value}>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      {items.map(item => (
        <DropdownMenuRadioItem className={CHOICE} key={item.value} value={item.value}>
          {item.label({}, { locale })}
        </DropdownMenuRadioItem>
      ))}
    </DropdownMenuRadioGroup>
  );
}

export function ViewOptions({
  model,
  defaultOpen = false,
}: {
  model: CaseListModel;
  defaultOpen?: boolean;
}) {
  const locale = useLocale();
  const { choices, change, reset } = model;
  const toggle = (item: Noise) =>
    change({
      noise: choices.noise.includes(item)
        ? choices.noise.filter(other => other !== item)
        : [...choices.noise, item],
    });
  return (
    <DropdownMenu defaultOpen={defaultOpen}>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.cases_view_options({}, { locale })}
            className={reset ? "text-fg-strong" : undefined}
            size="icon-sm"
            title={m.cases_view_options({}, { locale })}
            type="button"
            variant="quiet"
          />
        }
      >
        <Settings2 aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <Choice<SortBy>
          items={SORTS}
          label={m.cases_sort_by({}, { locale })}
          onChange={sortBy => change({ sortBy })}
          value={choices.sortBy}
        />
        <DropdownMenuSeparator className={DIVIDER} />
        <Choice<GroupBy>
          items={GROUPS}
          label={m.cases_group_by({}, { locale })}
          onChange={groupBy => change({ groupBy })}
          value={choices.groupBy}
        />
        <DropdownMenuSeparator className={DIVIDER} />
        <Choice
          items={ATTEMPTS}
          label={m.cases_groups({}, { locale })}
          onChange={next => change({ groupsOpen: next === "expanded" })}
          value={choices.groupsOpen ? "expanded" : "collapsed"}
        />
        <DropdownMenuSeparator className={DIVIDER} />
        <DropdownMenuGroup>
          <DropdownMenuLabel>{m.cases_noise({}, { locale })}</DropdownMenuLabel>
          {NOISE.map(item => (
            <DropdownMenuCheckboxItem
              checked={choices.noise.includes(item.value)}
              className={CHOICE}
              key={item.value}
              onCheckedChange={() => toggle(item.value)}
            >
              {item.label({}, { locale })}
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuGroup>
        {reset ? (
          <>
            <DropdownMenuSeparator className={DIVIDER} />
            <DropdownMenuItem onClick={reset}>
              <RotateCcw aria-hidden="true" />
              {m.cases_reset_view({}, { locale })}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
