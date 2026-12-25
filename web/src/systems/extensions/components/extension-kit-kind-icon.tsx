import {
  Boxes,
  Bot,
  CalendarClock,
  FileText,
  Hammer,
  HeartPulse,
  PanelTop,
  Plug,
  Repeat2,
  Webhook,
  Wrench,
  Zap,
  type LucideIcon,
} from "@compozy/ui/icons";

const KIT_KIND_ICONS: Record<string, LucideIcon> = {
  agent: Bot,
  "agent.heartbeat": HeartPulse,
  "agent.soul": FileText,
  "automation.job": CalendarClock,
  "automation.trigger": Zap,
  "hook.binding": Webhook,
  loop: Repeat2,
  mcp_server: Plug,
  skill: Wrench,
  tool: Hammer,
  window_layout: PanelTop,
};

/** The mark of one kit resource kind, in the row's icon well. An unknown kind keeps the generic mark. */
export function ExtensionKitKindIcon({ kind }: { kind: string }) {
  const Icon = KIT_KIND_ICONS[kind] ?? Boxes;
  return <Icon aria-hidden="true" className="size-4" />;
}
