import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { PaletteChipToolbar } from "./palette-chip-toolbar";

export interface PaletteDomainChip {
  readonly id: string;
  readonly label: string;
  readonly count: number;
}

export function OsPaletteDomainChips({
  active,
  chips,
  onChange,
}: {
  active: string;
  chips: readonly PaletteDomainChip[];
  onChange: (id: string) => void;
}) {
  const locale = useLocale();
  return (
    <PaletteChipToolbar
      activeId={active}
      chips={chips}
      label={m.shell_filter_results({}, { locale })}
      testIdPrefix="os-palette-domain-filter"
      onSelect={onChange}
    />
  );
}
