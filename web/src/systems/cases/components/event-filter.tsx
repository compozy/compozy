/** Which kinds of event show. The daemon filters; the address keeps the choice. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ListFilter } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Pill,
} from "@compozy/ui";

import { eventLabel } from "../lib/labels";
import { EVENT_KINDS } from "../types";

export function EventFilter({
  kinds,
  onChange,
}: {
  kinds: readonly string[];
  onChange: (kinds: string[]) => void;
}) {
  const locale = useLocale();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button size="sm" type="button" variant="quiet" />}>
        <ListFilter aria-hidden="true" />
        {m.cases_events_filter({}, { locale })}
        <Pill.Count count={kinds.length} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        {EVENT_KINDS.map(kind => (
          <DropdownMenuCheckboxItem
            checked={kinds.includes(kind)}
            key={kind}
            onCheckedChange={checked =>
              onChange(checked ? [...kinds, kind] : kinds.filter(item => item !== kind))
            }
          >
            {eventLabel(kind, locale)}
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
