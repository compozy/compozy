/** The places of the app that show the face of an agent. */
import type { ReactNode } from "react";

import type { CastAgent } from "./cast";
import {
  BoardCard,
  IconSeat,
  ListRow,
  MessageCard,
  OnMap,
  PanelHead,
  Picker,
  Tab,
  Toast,
} from "./places";

export interface Place {
  id: string;
  name: string;
  /** The size of the face there. */
  size: string;
  Seat: (props: { agent: CastAgent }) => ReactNode;
}

export const PLACES: readonly Place[] = [
  { id: "list", name: "Session List", size: "24 px", Seat: ListRow },
  {
    id: "icons",
    name: "Icon-only list",
    size: "30 px",
    Seat: IconSeat,
  },
  { id: "tab", name: "Tab", size: "16 px", Seat: Tab },
  { id: "map", name: "Map", size: "With its body", Seat: OnMap },
  { id: "board", name: "Kanban card", size: "24 px", Seat: BoardCard },
  { id: "panel", name: "Panel head", size: "40 px", Seat: PanelHead },
  {
    id: "message",
    name: "Message card",
    size: "24 px",
    Seat: MessageCard,
  },
  { id: "toast", name: "Notification", size: "32 px", Seat: Toast },
  { id: "picker", name: "Agent picker", size: "16 px", Seat: Picker },
];
