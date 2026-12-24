/** View options of a case (S10): its groups and the noise of All events. Kept for this window only. */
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

import { useCaseMemory } from "../hooks/use-case-memory";
import { caseMemory, isDefaultChoice, NOISE_TYPES, type GroupsChoice } from "../lib/view-memory";

const GROUPS = [
  { value: "collapsed", label: m.cases_groups_collapsed },
  { value: "expanded", label: m.cases_groups_expanded },
] as const;
const NOISE = {
  repeated_signals: m.cases_noise_repeated,
  messages: m.cases_noise_messages,
} as const;
const ITEM = "text-muted-foreground data-checked:font-medium data-checked:text-fg";

export function CaseViewOptions({ onGroups }: { onGroups: (groups: GroupsChoice) => void }) {
  const locale = useLocale();
  const { window, memory: choices } = useCaseMemory();
  const label = m.cases_view_options({}, { locale });
  const choose = (groups: GroupsChoice) => {
    caseMemory.trigger.groupsChosen({ window, groups });
    // A click on the current choice counts too: it undoes the groups opened one by one.
    onGroups(groups);
  };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button aria-label={label} size="icon-sm" title={label} type="button" variant="quiet" />
        }
      >
        <Settings2 aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuRadioGroup value={choices.groups}>
          <DropdownMenuLabel>{m.cases_groups({}, { locale })}</DropdownMenuLabel>
          {GROUPS.map(item => (
            <DropdownMenuRadioItem
              className={ITEM}
              key={item.value}
              onClick={() => choose(item.value)}
              value={item.value}
            >
              {item.label({}, { locale })}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuLabel>{m.cases_noise({}, { locale })}</DropdownMenuLabel>
          {NOISE_TYPES.map(noise => (
            <DropdownMenuCheckboxItem
              checked={choices.noise.includes(noise)}
              className={ITEM}
              key={noise}
              onCheckedChange={() => caseMemory.trigger.noiseToggled({ window, noise })}
            >
              {NOISE[noise]({}, { locale })}
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuGroup>
        {isDefaultChoice(choices) ? null : (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => {
                caseMemory.trigger.choicesReset({ window });
                onGroups("collapsed");
              }}
            >
              <RotateCcw aria-hidden="true" />
              {m.cases_reset_view({}, { locale })}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
