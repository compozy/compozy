import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import type { CmdPaletteViewPayload } from "../lib/cmd-palette-types";
import { PaletteChipToolbar } from "./palette-chip-toolbar";

type Chip = NonNullable<CmdPaletteViewPayload["chips"]>[number];

const ALL_CHIP_ID = "all";

export function PaletteViewChips({
  active,
  allCount,
  chips,
  onChange,
}: {
  active: string | null;
  allCount: number;
  chips: readonly Chip[];
  onChange: (id: string | null) => void;
}) {
  const locale = useLocale();
  return (
    <PaletteChipToolbar
      activeId={active ?? ALL_CHIP_ID}
      chips={[{ id: ALL_CHIP_ID, label: m.shell_all({}, { locale }), count: allCount }, ...chips]}
      label={m.shell_view_filters({}, { locale })}
      testIdPrefix="palette-view-chip"
      onSelect={id => onChange(id === ALL_CHIP_ID ? null : id)}
    />
  );
}
