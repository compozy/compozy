import FilePen from "lucide-react-native/icons/file-pen";
import FileText from "lucide-react-native/icons/file-text";
import FolderSearch from "lucide-react-native/icons/folder-search";
import Globe from "lucide-react-native/icons/globe";
import Hammer from "lucide-react-native/icons/hammer";
import Lightbulb from "lucide-react-native/icons/lightbulb";
import NotebookPen from "lucide-react-native/icons/notebook-pen";
import Plug from "lucide-react-native/icons/plug";
import Search from "lucide-react-native/icons/search";
import Terminal from "lucide-react-native/icons/terminal";
import Wrench from "lucide-react-native/icons/wrench";

import type { IconComponent } from "@/components/ui";

import type { PermissionSubject } from "./permission-request";

/** The desktop's icon of each tool (`web/src/systems/session/lib/tool-labels.ts`). */
const TOOL_ICONS: Record<string, IconComponent> = {
  Bash: Terminal,
  compozy__terminal_exec: Terminal,
  compozy__terminal_open: Terminal,
  Read: FileText,
  Write: FilePen,
  Edit: FilePen,
  NotebookEdit: NotebookPen,
  Grep: Search,
  Glob: FolderSearch,
  WebFetch: Globe,
  WebSearch: Globe,
  Task: Hammer,
  Agent: Hammer,
  ExitPlanMode: Lightbulb,
};

export function permissionIcon(tool: string, subject: PermissionSubject | null): IconComponent {
  const known = TOOL_ICONS[tool];
  if (known) return known;
  if (subject?.kind === "command") return Terminal;
  if (subject?.kind === "change") return FilePen;
  return tool.startsWith("mcp__") ? Plug : Wrench;
}
