/** View options of a case (S10): its groups and its noise. The switch beside it sets the view. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { DropdownMenuCheckboxItem, DropdownMenuGroup, DropdownMenuLabel } from "@compozy/ui";

import {
  ChoiceSeparator,
  RadioChoice,
  ViewOptionsMenu,
} from "../case-tracking-shared/view-options-menu";
import type { CaseViewModel } from "./use-case-view";

const ATTEMPTS = [
  { value: "collapsed", label: m.cases_groups_collapsed },
  { value: "expanded", label: m.cases_groups_expanded },
] as const;
const NOISE = [
  { value: "quiet", label: m.cases_noise_quiet },
  { value: "repeated", label: m.cases_noise_repeated },
] as const;

export function CaseOptions({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { options } = model;
  return (
    <ViewOptionsMenu defaultOpen={options.startOpen} reset={options.reset}>
      <RadioChoice
        items={ATTEMPTS}
        label={m.cases_groups({}, { locale })}
        onChange={options.setGroups}
        value={options.groups}
      />
      <ChoiceSeparator />
      <DropdownMenuGroup>
        <DropdownMenuLabel>{m.cases_noise({}, { locale })}</DropdownMenuLabel>
        {NOISE.map(item => (
          <DropdownMenuCheckboxItem
            checked={options.noise.has(item.value)}
            className="text-muted-foreground data-checked:font-medium data-checked:text-fg"
            key={item.value}
            onCheckedChange={() => options.toggleNoise(item.value)}
          >
            {item.label({}, { locale })}
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuGroup>
    </ViewOptionsMenu>
  );
}
