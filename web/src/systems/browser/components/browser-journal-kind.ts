import type { TimelineEventProps } from "@compozy/ui";
import {
  AlertCircle,
  Code,
  Eye,
  FileText,
  ImageIcon,
  MessageSquare,
  Monitor,
  ScrollText,
  Timer,
  Globe,
  Hand,
  History,
  KeyRound,
  X,
} from "@compozy/ui/icons";

interface JournalKind {
  label: string;
  icon: NonNullable<TimelineEventProps["icon"]>;
  tone: NonNullable<TimelineEventProps["tone"]>;
  family: string;
}

const kinds = new Map<string, JournalKind>([
  ["open", { label: "Opened the tab", icon: Globe, tone: "neutral", family: "navigation" }],
  ["close", { label: "Closed the tab", icon: X, tone: "neutral", family: "tab" }],
  ["navigate", { label: "Visited a page", icon: Globe, tone: "neutral", family: "navigation" }],
  ["act", { label: "Used the page", icon: Hand, tone: "neutral", family: "action" }],
  ["evaluate", { label: "Ran a script", icon: Code, tone: "neutral", family: "action" }],
  ["get", { label: "Read the tab state", icon: Eye, tone: "neutral", family: "read" }],
  ["snapshot", { label: "Read the page", icon: FileText, tone: "neutral", family: "read" }],
  ["logs", { label: "Read the page logs", icon: ScrollText, tone: "neutral", family: "read" }],
  ["wait", { label: "Waited for the page", icon: Timer, tone: "neutral", family: "wait" }],
  ["control", { label: "Changed control", icon: Hand, tone: "info", family: "control" }],
  ["runtime", { label: "Changed the runtime", icon: Monitor, tone: "info", family: "runtime" }],
  [
    "save_screenshot",
    { label: "Saved a screenshot", icon: ImageIcon, tone: "neutral", family: "screenshot" },
  ],
  [
    "annotation-commit",
    { label: "Sent an annotation", icon: MessageSquare, tone: "neutral", family: "annotation" },
  ],
  [
    "request-login",
    { label: "Requested sign-in", icon: KeyRound, tone: "attn", family: "sign-in" },
  ],
  ["login-ack", { label: "Acknowledged sign-in", icon: KeyRound, tone: "attn", family: "sign-in" }],
  [
    "login-resolve",
    { label: "Answered the sign-in request", icon: KeyRound, tone: "attn", family: "sign-in" },
  ],
  ["error", { label: "An action failed", icon: AlertCircle, tone: "destructive", family: "error" }],
]);

export function browserJournalKind(kind: string): JournalKind {
  return (
    kinds.get(kind) ?? { label: "Other activity", icon: History, tone: "neutral", family: kind }
  );
}
