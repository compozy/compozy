/** Icons of calls, turns and model time. The waterfall and the flame use the same ones. */
import {
  Brain,
  CircleHelp,
  FileText,
  Globe,
  Hourglass,
  type LucideIcon,
  MessageSquare,
  Pencil,
  Search,
  Terminal,
  TriangleAlert,
  Waypoints,
  Wrench,
} from "../../../icons";
import { cn } from "../../../lib/utils";
import type { TraceNode } from "./trace-model";
import type { TraceCallKind } from "./trace-types";

const CALL_ICON: Record<TraceCallKind, LucideIcon> = {
  read: FileText,
  search: Search,
  edit: Pencil,
  run: Terminal,
  web: Globe,
  message: MessageSquare,
  other: Wrench,
};

function glyphOf(node: TraceNode): { icon: LucideIcon; className?: string } | null {
  if (node.kind === "model") return { icon: Brain };
  if (node.kind === "call") return { icon: CALL_ICON[node.callKind ?? "other"] };
  if (node.kind === "root") return { icon: Waypoints };
  if (node.turnKind === "ask") return { icon: CircleHelp, className: "text-attn" };
  if (node.turnKind === "wait") return { icon: Hourglass };
  if (node.state === "failed") return { icon: TriangleAlert, className: "text-destructive" };
  return null;
}

export interface TraceMarkProps {
  node: TraceNode;
  className?: string;
}

/** Face of a row, icon of a call, or a dot for a normal turn. */
export function TraceMark({ node, className }: TraceMarkProps) {
  if (node.mark) return <span className="grid shrink-0 place-items-center">{node.mark}</span>;
  const glyph = glyphOf(node);
  if (!glyph) {
    return <span aria-hidden="true" className="size-1.5 shrink-0 rounded-pill bg-current" />;
  }
  const Icon = glyph.icon;
  return (
    <Icon
      aria-hidden="true"
      className={cn("size-3 shrink-0 text-muted-foreground", glyph.className, className)}
    />
  );
}
