import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import { SettingRow } from "@/systems/settings";

export interface ThisComputerNameRowProps {
  onRename: () => void;
}

/** Settings row that opens the rename dialog for this computer's CompozyOS Cloud name. */
export function ThisComputerNameRow({ onRename }: ThisComputerNameRowProps) {
  const locale = useLocale();

  return (
    <SettingRow
      control={
        <Button
          data-testid="rename-this-computer"
          onClick={onRename}
          size="xs"
          type="button"
          variant="outline"
        >
          {m.computers_rename({}, { locale })}
        </Button>
      }
      description={m.computers_your_other_devices_including_your_phone_show_this({}, { locale })}
      label={m.computers_computer_name({}, { locale })}
    />
  );
}
