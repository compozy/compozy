import {
  Bot,
  Cpu,
  Eye,
  Info,
  MessageCircleQuestion,
  MessageSquare,
  Repeat,
  ShieldQuestion,
  SquareTerminal,
  Zap,
  type LucideIcon,
} from "@compozy/ui/icons";

const ITEM_ICONS: Record<string, LucideIcon> = {
  turn: MessageSquare,
  terminal: SquareTerminal,
  process: Cpu,
  question: MessageCircleQuestion,
  permission: ShieldQuestion,
  monitor: Eye,
  input: MessageSquare,
  subagent: Bot,
  loop: Repeat,
  automation: Zap,
};

/** The kind of work that a restart touched. A kind from a newer daemon gets the general icon. */
export function RestartItemIcon({ kind }: { kind: string }) {
  const Icon = ITEM_ICONS[kind] ?? Info;
  return <Icon aria-hidden="true" className="size-3.5 text-subtle" />;
}
