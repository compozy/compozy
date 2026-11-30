import { Button } from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";

export interface ThisComputerNameRowProps {
  onRename: () => void;
}

/** Settings row that opens the rename dialog for this computer's CompozyOS Cloud name. */
export function ThisComputerNameRow({ onRename }: ThisComputerNameRowProps) {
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
          Rename
        </Button>
      }
      description="Your other devices, including your phone, show this name for this computer."
      label="Computer name"
    />
  );
}
