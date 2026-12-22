import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import { Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";

import { SESSION_ACTION_ICON } from "../list/session-action-icons";
import type { SessionAction, SessionMenuItem } from "../list/session-menu";

interface Tile {
  action: SessionAction;
  /** The short name of the verb. */
  word: (inputs: Record<string, never>, options: { locale: Locale }) => string;
}

/** The place of each tile. The menu offers at most one verb of each place. */
const TILES: readonly (readonly Tile[])[] = [
  [{ action: "fork", word: m.mobile_details_tile_fork }],
  [
    { action: "pin", word: m.mobile_details_tile_pin },
    { action: "unpin", word: m.mobile_details_tile_unpin },
  ],
  [
    { action: "later", word: m.mobile_details_tile_later },
    { action: "resume", word: m.mobile_details_tile_resume },
  ],
  [
    { action: "archive", word: m.mobile_details_tile_archive },
    { action: "unarchive", word: m.mobile_details_tile_unarchive },
  ],
];

/** The four quick verbs of the sheet. A verb that the session cannot take now has no tile. */
export function SessionTiles({
  verbs,
  onAction,
}: {
  verbs: readonly (readonly SessionMenuItem[])[];
  onAction(action: SessionAction): void;
}) {
  const locale = useLocale();
  const offered = new Map(verbs.flat().map(item => [item.action, item]));
  const tiles = TILES.flatMap(place => place.find(({ action }) => offered.has(action)) ?? []);
  if (tiles.length === 0) return null;
  return (
    <View className="flex-row gap-2 px-4 pb-2 pt-3">
      {tiles.map(({ action, word }) => (
        <Pressable
          key={action}
          accessibilityRole="button"
          accessibilityLabel={offered.get(action)?.label ?? word({}, { locale })}
          onPress={() => onAction(action)}
          className="min-h-15.5 min-w-0 flex-1 items-center justify-center gap-1.25 rounded-lg bg-surface-2 px-1 py-2 active:bg-selected"
        >
          <Icon icon={SESSION_ACTION_ICON[action]} size={20} />
          <Text variant="badge" numberOfLines={1} maxFontSizeMultiplier={1.5}>
            {word({}, { locale })}
          </Text>
        </Pressable>
      ))}
    </View>
  );
}
