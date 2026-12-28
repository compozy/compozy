import Archive from "lucide-react-native/icons/archive";
import Bookmark from "lucide-react-native/icons/bookmark";
import CheckCheck from "lucide-react-native/icons/check-check";
import Copy from "lucide-react-native/icons/copy";
import GitBranch from "lucide-react-native/icons/git-branch";
import GitFork from "lucide-react-native/icons/git-fork";
import MessageSquare from "lucide-react-native/icons/message-square";
import Pencil from "lucide-react-native/icons/pencil";
import Pin from "lucide-react-native/icons/pin";
import PinOff from "lucide-react-native/icons/pin-off";
import RotateCcw from "lucide-react-native/icons/rotate-ccw";
import Share from "lucide-react-native/icons/share";
import Square from "lucide-react-native/icons/square";
import Tag from "lucide-react-native/icons/tag";
import Trash2 from "lucide-react-native/icons/trash-2";
import Undo2 from "lucide-react-native/icons/undo-2";

import type { IconComponent } from "@/components/ui";

import type { SessionAction } from "./session-menu";

/** The icons of the desktop menu for the same verbs. */
export const SESSION_ACTION_ICON: Record<SessionAction, IconComponent> = {
  open: MessageSquare,
  "mark-seen": CheckCheck,
  "mark-family-seen": CheckCheck,
  rename: Pencil,
  labels: Tag,
  pin: Pin,
  unpin: PinOff,
  fork: GitFork,
  "copy-title": Copy,
  "copy-branch": GitBranch,
  "share-pull-request": Share,
  later: Bookmark,
  resume: Undo2,
  archive: Archive,
  unarchive: RotateCcw,
  stop: Square,
  delete: Trash2,
};
