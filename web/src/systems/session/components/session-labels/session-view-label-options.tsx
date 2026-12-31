import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { Columns3, Tag } from "@compozy/ui/icons";

import {
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  Icon,
} from "@compozy/ui";

import {
  findFacetByGroupRef,
  formatSharedGroupTitle,
  namedLabelGroupFacets,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import { SESSION_MENU_CHOICE_ITEM } from "../../lib/session-menu-choice-class";

export interface SessionViewLabelOptions {
  facets: readonly SharedLabelFacet[];
  sortGroup: SessionLabelRef | null;
  /** Absent where the list cannot sort by a label (the Pinned shelf): the submenu is hidden. */
  onSortGroupChange?: (group: SessionLabelRef | null) => void;
  /** List grouping by a named label group (`_uiux.md` §E). */
  groupByGroup?: SessionLabelRef | null;
  onGroupByGroupChange?: (group: SessionLabelRef | null) => void;
  /** Kanban column mode: Status (`null`) or a named label group (`_uiux.md` §F). */
  columnGroup?: SessionLabelRef | null;
  onColumnGroupChange?: (group: SessionLabelRef | null) => void;
}

export function LabelSortSubmenu({
  facets,
  sortGroup,
  onSortGroupChange,
  testId,
}: {
  facets: readonly SharedLabelFacet[];
  sortGroup: SessionLabelRef | null;
  onSortGroupChange: (group: SessionLabelRef | null) => void;
  testId: string;
}) {
  const locale = useLocale();

  const groups = namedLabelGroupFacets(facets);
  if (groups.length === 0) return null;
  const activeKey = findFacetByGroupRef(groups, sortGroup)?.key ?? "";

  return (
    <DropdownMenuSub>
      <DropdownMenuSubTrigger
        className={SESSION_MENU_CHOICE_ITEM}
        data-testid={`${testId}-sort-labels`}
      >
        <Icon as={Tag} size="sm" />
        {m.session_labels_labels_2({}, { locale })}
      </DropdownMenuSubTrigger>
      <DropdownMenuSubContent className="min-w-44">
        <DropdownMenuRadioGroup
          value={activeKey}
          onValueChange={key => {
            const match = groups.find(facet => facet.key === key);
            if (match?.anchor) onSortGroupChange(match.anchor);
          }}
        >
          {groups.map(facet => (
            <DropdownMenuRadioItem
              key={facet.key}
              value={facet.key}
              className={SESSION_MENU_CHOICE_ITEM}
              data-testid={`${testId}-sort-label-${facet.group!.name_key}`}
            >
              <Icon as={Tag} size="sm" />
              {formatSharedGroupTitle(facet, groups, locale)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuSubContent>
    </DropdownMenuSub>
  );
}

export function LabelGroupRadioItems({
  facets,
  groupByGroup,
  onGroupByGroupChange,
  testId,
}: {
  facets: readonly SharedLabelFacet[];
  groupByGroup: SessionLabelRef | null;
  onGroupByGroupChange: (group: SessionLabelRef | null) => void;
  testId: string;
}) {
  const locale = useLocale();

  const groups = namedLabelGroupFacets(facets);
  if (groups.length === 0) return null;
  const activeKey = findFacetByGroupRef(groups, groupByGroup)?.key ?? "";

  return (
    <DropdownMenuRadioGroup
      value={activeKey}
      onValueChange={key => {
        const match = groups.find(facet => facet.key === key);
        if (match?.anchor) onGroupByGroupChange(match.anchor);
      }}
    >
      {groups.map(facet => (
        <DropdownMenuRadioItem
          key={facet.key}
          value={facet.key}
          className={SESSION_MENU_CHOICE_ITEM}
          data-testid={`${testId}-group-by-label-${facet.group!.name_key}`}
        >
          <Icon as={Tag} size="sm" />
          {formatSharedGroupTitle(facet, groups, locale)}
        </DropdownMenuRadioItem>
      ))}
    </DropdownMenuRadioGroup>
  );
}

export function LabelColumnsSection({
  facets,
  columnGroup,
  onColumnGroupChange,
  testId,
}: {
  facets: readonly SharedLabelFacet[];
  columnGroup: SessionLabelRef | null;
  onColumnGroupChange: (group: SessionLabelRef | null) => void;
  testId: string;
}) {
  const locale = useLocale();

  const groups = namedLabelGroupFacets(facets);
  const activeValue = columnGroup
    ? (findFacetByGroupRef(groups, columnGroup)?.key ?? "__status__")
    : "__status__";

  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{m.session_labels_columns({}, { locale })}</DropdownMenuLabel>
      <DropdownMenuRadioGroup
        value={activeValue}
        onValueChange={value => {
          if (value === "__status__") {
            onColumnGroupChange(null);
            return;
          }
          const match = groups.find(facet => facet.key === value);
          if (match?.anchor) onColumnGroupChange(match.anchor);
        }}
      >
        <DropdownMenuRadioItem
          value="__status__"
          className={SESSION_MENU_CHOICE_ITEM}
          data-testid={`${testId}-columns-status`}
        >
          <Icon as={Columns3} size="sm" />
          {m.session_labels_status({}, { locale })}
        </DropdownMenuRadioItem>
        {groups.map(facet => (
          <DropdownMenuRadioItem
            key={facet.key}
            value={facet.key}
            className={SESSION_MENU_CHOICE_ITEM}
            data-testid={`${testId}-columns-label-${facet.group!.name_key}`}
          >
            <Icon as={Tag} size="sm" />
            {formatSharedGroupTitle(facet, groups, locale)}
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
    </DropdownMenuGroup>
  );
}
