import { useLocale } from "@compozy/i18n/react";
import { Pill, cn } from "@compozy/ui";

export interface PaletteChipToolbarItem {
  id: string;
  label: string;
  count?: number | null;
}

export function PaletteChipToolbar({
  activeId,
  chips,
  label,
  onSelect,
  testIdPrefix,
}: {
  activeId: string | null;
  chips: readonly PaletteChipToolbarItem[];
  label: string;
  onSelect: (id: string) => void;
  testIdPrefix: string;
}) {
  const locale = useLocale();
  return (
    <div
      aria-label={label}
      className="flex gap-1 overflow-x-auto border-b border-line px-4 py-1.5"
      role="toolbar"
    >
      {chips.map(chip => {
        const countLabel = chip.count == null ? null : chip.count.toLocaleString(locale);
        const active = activeId === chip.id;
        return (
          <Pill
            key={chip.id}
            active={active}
            className={cn("text-small-body", active ? "text-fg" : "bg-transparent text-subtle")}
            aria-label={countLabel === null ? chip.label : `${chip.label}, ${countLabel}`}
            data-testid={`${testIdPrefix}-${chip.id}`}
            render={<button type="button" />}
            size="md"
            tone="neutral"
            onClick={() => onSelect(chip.id)}
          >
            {chip.label}
            {countLabel === null ? null : (
              <span className="tabular-nums text-subtle">{countLabel}</span>
            )}
          </Pill>
        );
      })}
    </div>
  );
}
