import * as m from "@compozy/i18n/messages/mobile_session";
import { useLocale } from "@compozy/i18n/react";
import { MenuView, type MenuAction } from "@expo/ui/community/menu";
import Ellipsis from "lucide-react-native/icons/ellipsis";
import { View } from "react-native";

import { Icon } from "@/components/ui";
import { haptic } from "@/lib/haptics";

import type { SessionAction, SessionMenuItem } from "./list/session-menu";

/** The system symbols of `SESSION_ACTION_ICON`. A native menu cannot draw the icons of the app. */
const ACTION_SYMBOL: Record<SessionAction, MenuAction["image"]> = {
  open: "bubble.left",
  "mark-seen": "checkmark.circle",
  "mark-family-seen": "checkmark.circle",
  rename: "pencil",
  labels: "tag",
  pin: "pin",
  unpin: "pin.slash",
  fork: "arrow.triangle.branch",
  "copy-title": "doc.on.doc",
  "copy-branch": "doc.on.doc",
  "share-pull-request": "square.and.arrow.up",
  later: "bookmark",
  resume: "arrow.uturn.backward",
  archive: "archivebox",
  unarchive: "tray.and.arrow.up",
  stop: "stop.circle",
  delete: "trash",
};

const DETAILS = "details";
const CHANGES = "changes";

export interface SessionHeaderMenuProps {
  /** The verbs that the session can take now (`sessionMenu`). */
  verbs: readonly (readonly SessionMenuItem[])[];
  onAction(action: SessionAction): void;
  onOpenDetails(): void;
  /** Absent while the computer does not answer. */
  onOpenChanges?(): void;
}

/** The menu of an open session: its own screens first, and then the verbs of the session list. */
export function SessionHeaderMenu({
  verbs,
  onAction,
  onOpenDetails,
  onOpenChanges,
}: SessionHeaderMenuProps) {
  const locale = useLocale();
  const groups = verbs
    // The session is already open.
    .map(group => group.filter(({ action }) => action !== "open"))
    .filter(group => group.length > 0);
  const actions: MenuAction[] = [
    { id: DETAILS, title: m.mobile_session_details({}, { locale }), image: "info.circle" },
    ...(onOpenChanges
      ? [
          {
            id: CHANGES,
            title: m.mobile_session_changes({}, { locale }),
            image: "plus.forwardslash.minus",
          } as const,
        ]
      : []),
    ...groups.map((group, index): MenuAction => ({
      id: `group:${index}`,
      title: "",
      displayInline: true,
      subactions: group.map(({ action, label, destructive }) => ({
        id: action,
        title: label,
        image: ACTION_SYMBOL[action],
        attributes: { destructive },
      })),
    })),
  ];
  const select = (id: string) => {
    haptic("selection");
    if (id === DETAILS) return onOpenDetails();
    if (id === CHANGES) return onOpenChanges?.();
    const chosen = groups.flat().find(({ action }) => action === id);
    if (chosen) onAction(chosen.action);
  };
  return (
    <MenuView actions={actions} onPressAction={({ nativeEvent }) => select(nativeEvent.event)}>
      <View
        className="size-11 items-center justify-center"
        accessible
        accessibilityRole="button"
        accessibilityLabel={m.mobile_session_actions({}, { locale })}
      >
        <View className="size-9.5 items-center justify-center rounded-pill bg-surface-2">
          <Icon icon={Ellipsis} size={19} />
        </View>
      </View>
    </MenuView>
  );
}
