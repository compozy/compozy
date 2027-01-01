/** The apps that the invented MacBook Pro has, and the agents that can use some of them. */
import {
  AppWindow,
  Calendar,
  FileText,
  Globe,
  Hammer,
  Inbox,
  KeyRound,
  ListChecks,
  NotebookPen,
  Palette,
  Settings,
  SquareTerminal,
  Columns3,
  Users,
} from "@compozy/ui/icons";
import { LinearLogo, SlackLogo } from "@compozy/ui/logos";
import type { ComponentType } from "react";

import type { DraftAgent } from "../always-on-agents-shared/fixtures";
import type { DraftLocale } from "../always-on-parity-shared/locale";
import { ASSISTANT, LEDGER, PROJECT, RELEASES, SUPPORT } from "../always-on-parity-shared/world";
import type { Access, Refusal } from "./copy";

type Glyph = ComponentType<{ className?: string }>;

export interface InstalledApp {
  id: string;
  name: string;
  /** The name that macOS shows in Portuguese, when it is different. */
  pt?: string;
  icon: Glyph;
  refusal?: Refusal;
}

export const APPS: readonly InstalledApp[] = [
  { id: "com.adobe.Reader", name: "Adobe Acrobat Reader", icon: FileText },
  { id: "com.seriflabs.affinity", name: "Affinity Designer 2", icon: Palette },
  { id: "com.apple.iCal", name: "Calendar", pt: "Calendário", icon: Calendar },
  { id: "com.apple.AddressBook", name: "Contacts", pt: "Contatos", icon: Users },
  { id: "com.figma.Desktop", name: "Figma", icon: Palette },
  { id: "com.apple.iWork.Keynote", name: "Keynote", icon: AppWindow },
  { id: "com.linear", name: "Linear", icon: LinearLogo },
  { id: "com.apple.mail", name: "Mail", icon: Inbox },
  { id: "com.apple.Maps", name: "Maps", pt: "Mapas", icon: AppWindow },
  { id: "com.microsoft.Excel", name: "Microsoft Excel", icon: Columns3 },
  { id: "com.microsoft.Word", name: "Microsoft Word", icon: FileText },
  { id: "com.apple.Notes", name: "Notes", pt: "Notas", icon: NotebookPen },
  { id: "com.apple.iWork.Numbers", name: "Numbers", icon: Columns3 },
  { id: "com.apple.iWork.Pages", name: "Pages", icon: FileText },
  { id: "com.apple.Preview", name: "Preview", pt: "Pré-Visualização", icon: AppWindow },
  { id: "com.apple.reminders", name: "Reminders", pt: "Lembretes", icon: ListChecks },
  { id: "com.tinyspeck.slackmacgap", name: "Slack", icon: SlackLogo },
  { id: "com.apple.TextEdit", name: "TextEdit", pt: "Editor de Texto", icon: FileText },
  { id: "com.apple.dt.Xcode", name: "Xcode", icon: Hammer },
  { id: "com.1password", name: "1Password", icon: KeyRound, refusal: "password_manager" },
  { id: "company.thebrowser.Browser", name: "Arc", icon: Globe, refusal: "browser" },
  { id: "com.compozy.os", name: "CompozyOS", icon: AppWindow, refusal: "compozy" },
  { id: "com.mitchellh.ghostty", name: "Ghostty", icon: SquareTerminal, refusal: "terminal" },
  { id: "com.google.Chrome", name: "Google Chrome", icon: Globe, refusal: "browser" },
  {
    id: "com.apple.Passwords",
    name: "Passwords",
    pt: "Senhas",
    icon: KeyRound,
    refusal: "password_manager",
  },
  { id: "com.apple.Safari", name: "Safari", icon: Globe, refusal: "browser" },
  {
    id: "com.apple.systempreferences",
    name: "System Settings",
    pt: "Ajustes do Sistema",
    icon: Settings,
    refusal: "system_settings",
  },
  {
    id: "com.apple.ScriptEditor2",
    name: "Script Editor",
    pt: "Editor de Scripts",
    icon: SquareTerminal,
    refusal: "terminal",
  },
  { id: "com.apple.Terminal", name: "Terminal", icon: SquareTerminal, refusal: "terminal" },
];

export const appName = (app: InstalledApp, locale: DraftLocale) =>
  locale === "pt-BR" ? (app.pt ?? app.name) : app.name;

export function AppGlyph({ app }: { app: InstalledApp }) {
  const Icon = app.icon;
  return (
    <span
      aria-hidden="true"
      className="flex size-7 shrink-0 items-center justify-center rounded-md bg-fg/7 text-fg-2"
    >
      <Icon className="size-4" />
    </span>
  );
}

export interface Grant {
  app: string;
  access: Access;
}

/** One agent in one project. A permission belongs to this pair. */
export interface Holder {
  id: string;
  agent: DraftAgent;
  project: string;
  grants: readonly Grant[];
}

export const NUMBERS = "com.apple.iWork.Numbers";
export const ACTING = "assistant";

export const HOLDERS: readonly Holder[] = [
  {
    id: ACTING,
    agent: ASSISTANT,
    project: PROJECT,
    grants: [
      { app: NUMBERS, access: "control" },
      { app: "com.apple.Notes", access: "control" },
      { app: "com.apple.iCal", access: "read" },
      { app: "com.apple.mail", access: "read" },
    ],
  },
  {
    id: "ledger",
    agent: LEDGER,
    project: "billing-api",
    grants: [
      { app: "com.microsoft.Excel", access: "control" },
      { app: "com.apple.Preview", access: "read" },
    ],
  },
  {
    id: "support",
    agent: SUPPORT,
    project: PROJECT,
    grants: [{ app: "com.tinyspeck.slackmacgap", access: "read" }],
  },
  { id: "releases", agent: RELEASES, project: PROJECT, grants: [] },
  { id: "assistant-billing", agent: ASSISTANT, project: "billing-api", grants: [] },
];
