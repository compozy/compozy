import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
/** Everything linked to a session, urgent first. Past a handful, grouped and with Done folded. */
import { useState } from "react";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Empty,
  ListGroup,
} from "@compozy/ui";

import {
  linkGroupLabels,
  LIST_FOLD_DONE_MIN,
  LIST_GROUPS_MIN,
  groupLinks,
  linkKey,
  matchesLink,
  type LinkGroup,
  type SessionLinkedWorkItem,
} from "../../lib/session-linked-work";
import { SessionLinkRow, type SessionLinkActions } from "./session-link-row";

export interface SessionLinkListProps {
  items: readonly SessionLinkedWorkItem[];
  query: string;
  agentLabel: string;
  actions: SessionLinkActions;
  /** The item whose menu is pinned open for review, by `linkKey`. */
  openMenuFor?: string;
  /** The item whose details are pinned open for review, by `linkKey`. */
  openDetailFor?: string;
}

const GROUP_HEADER = {
  className: "sticky top-0 z-20 border-b-0 bg-popover px-3 pt-3 pb-1.5",
};

function GroupRows({ group, list }: { group: LinkGroup; list: SessionLinkListProps }) {
  return (
    <>
      {group.items.map(item => {
        const key = linkKey(item);
        return (
          <SessionLinkRow
            actions={list.actions}
            agentLabel={list.agentLabel}
            detailOpen={key === list.openDetailFor}
            item={item}
            key={key}
            menuOpen={key === list.openMenuFor}
          />
        );
      })}
    </>
  );
}

function DoneGroup({ group, list }: { group: LinkGroup; list: SessionLinkListProps }) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  return (
    <Collapsible onOpenChange={setOpen} open={open}>
      <ListGroup.Header
        {...GROUP_HEADER}
        actions={
          <CollapsibleTrigger render={<Button size="xs" type="button" variant="quiet" />}>
            {open ? m.session_work_hide({}, { locale }) : m.session_work_show({}, { locale })}
          </CollapsibleTrigger>
        }
        count={group.items.length}
        label={linkGroupLabels(locale).done}
      />
      <CollapsibleContent>
        <ListGroup.Items className="gap-0.5">
          <GroupRows group={group} list={list} />
        </ListGroup.Items>
      </CollapsibleContent>
    </Collapsible>
  );
}

export function SessionLinkList(list: SessionLinkListProps) {
  const locale = useLocale();

  const { items, query } = list;
  const groups = groupLinks(
    items.filter(item => matchesLink(item, query)),
    locale
  );
  const foldDone = items.length >= LIST_FOLD_DONE_MIN && query === "";
  if (groups.length === 0) {
    return (
      <Empty
        className="py-8"
        description={m.session_work_try_a_number_a_word_from_the_title({}, { locale })}
        fill={false}
        size="compact"
        title={m.session_work_nothing_matches({}, { locale })}
      />
    );
  }
  if (items.length < LIST_GROUPS_MIN) {
    return (
      <ListGroup itemsProps={{ className: "gap-0.5" }}>
        {groups.map(group => (
          <GroupRows group={group} key={group.id} list={list} />
        ))}
      </ListGroup>
    );
  }
  return groups.map(group =>
    group.id === "done" && foldDone ? (
      <DoneGroup group={group} key={group.id} list={list} />
    ) : (
      <ListGroup
        count={group.items.length}
        headerProps={GROUP_HEADER}
        itemsProps={{ className: "gap-0.5" }}
        key={group.id}
        label={linkGroupLabels(locale)[group.id]}
      >
        <GroupRows group={group} list={list} />
      </ListGroup>
    )
  );
}
