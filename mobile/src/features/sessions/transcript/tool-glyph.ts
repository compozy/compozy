import Bot from "lucide-react-native/icons/bot";
import FilePen from "lucide-react-native/icons/file-pen";
import FileText from "lucide-react-native/icons/file-text";
import FolderOpen from "lucide-react-native/icons/folder-open";
import Globe from "lucide-react-native/icons/globe";
import Layers from "lucide-react-native/icons/layers";
import Plug from "lucide-react-native/icons/plug";
import Search from "lucide-react-native/icons/search";
import Sparkles from "lucide-react-native/icons/sparkles";
import Terminal from "lucide-react-native/icons/terminal";
import Wrench from "lucide-react-native/icons/wrench";

import type { IconComponent } from "@/components/ui";

import type { ToolCallView } from "./tool-call-model";
import type { ToolKind } from "./tool-description";

export const TOOL_GLYPH: Record<ToolKind, IconComponent> = {
  command: Terminal,
  read: FileText,
  list: FolderOpen,
  search: Search,
  edit: FilePen,
  web: Globe,
  agent: Bot,
  skill: Sparkles,
  plug: Plug,
  other: Wrench,
};

/** The glyph of a group: the one of its calls when they all do the same, or a stack. */
export function groupGlyph(calls: readonly ToolCallView[]): IconComponent {
  const [first] = calls;
  return first && calls.every(call => call.kind === first.kind) ? TOOL_GLYPH[first.kind] : Layers;
}
