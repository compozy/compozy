/**
 * Extension brand marks and built-in icon tokens for transcript component cards.
 *
 * Reuses `MarketplaceEntryLogo`, `@compozy/ui/logos` (`LinearLogo`, `GithubLogo`), `@compozy/ui/icons`,
 * and bundled monochrome SVG marks from `./brand-marks` so every domain extension renders cleanly
 * across light and dark themes with zero network fetches.
 */
import {
  Activity,
  Blocks,
  Bookmark,
  Briefcase,
  ChartBar,
  CircleAlert,
  CircleCheck,
  ClipboardCheck,
  Clock3,
  Coins,
  Compass,
  FileText,
  GitBranch,
  GitPullRequest,
  Globe,
  Hash,
  Info,
  Layers,
  MailIcon,
  Megaphone,
  Moon,
  Package,
  Route,
  Scale,
  Send,
  ShieldCheck,
  Sparkles,
  SquareTerminal,
  Star,
  Sun,
  Target,
  UserRound,
  Users,
  Workflow,
  Zap,
  type LucideIcon,
} from "@compozy/ui/icons";
import { GithubLogo, LinearLogo } from "@compozy/ui/logos";
import type { ComponentType, SVGProps } from "react";

import { KindIcon, cn } from "@compozy/ui";

import { MarketplaceEntryLogo } from "@/systems/marketplace/components/marketplace-entry-logo";

import {
  AwsMark,
  BufferMark,
  CalendarMark,
  HubSpotMark,
  MetaMark,
  PlacesMark,
  SentryMark,
  SheetsMark,
  ShippingMark,
  StripeMark,
  WeatherMark,
} from "./brand-marks";
import type { TranscriptIconToken } from "./types";

export { SentryMark };

/** The only props the marks receive here; brand logos narrow other SVG attributes (`mode`). */
type BrandGlyph = ComponentType<Pick<SVGProps<SVGSVGElement>, "aria-hidden" | "className">>;

const BRAND_GLYPHS: Readonly<Record<string, BrandGlyph>> = {
  linear: LinearLogo,
  github: GithubLogo,
  sentry: SentryMark,
  sheets: SheetsMark,
  "google-sheets": SheetsMark,
  stripe: StripeMark,
  meta: MetaMark,
  meta_ads: MetaMark,
  "meta-ads": MetaMark,
  hubspot: HubSpotMark,
  aws: AwsMark,
  "aws-cost": AwsMark,
  weather: WeatherMark,
  calendar: CalendarMark,
  shipping: ShippingMark,
  buffer: BufferMark,
  places: PlacesMark,
};

const LUCIDE_TOKENS: Record<
  Exclude<
    TranscriptIconToken,
    | "linear"
    | "github"
    | "sentry"
    | "sheets"
    | "stripe"
    | "meta"
    | "hubspot"
    | "aws"
    | "weather"
    | "calendar"
    | "shipping"
    | "buffer"
    | "places"
  >,
  LucideIcon
> = {
  issue: Layers,
  workflow: Workflow,
  bug: CircleAlert,
  release: ClipboardCheck,
  check: CircleCheck,
  clock: Clock3,
  "git-branch": GitBranch,
  "git-pr": GitPullRequest,
  layers: Layers,
  shield: ShieldCheck,
  terminal: SquareTerminal,
  sparkles: Sparkles,
  activity: Activity,
  sun: Sun,
  moon: Moon,
  package: Package,
  route: Route,
  megaphone: Megaphone,
  coins: Coins,
  "chart-bar": ChartBar,
  users: Users,
  user: UserRound,
  mail: MailIcon,
  "file-text": FileText,
  globe: Globe,
  star: Star,
  compass: Compass,
  briefcase: Briefcase,
  target: Target,
  bookmark: Bookmark,
  alert: CircleAlert,
  info: Info,
  send: Send,
  zap: Zap,
  scale: Scale,
  tag: Hash,
};

/** Renders a bundled brand mark or Lucide token icon (default 16 px; pass `size-5` for 20 px headers). */
export function TranscriptTokenIcon({
  token,
  className,
}: {
  token?: TranscriptIconToken;
  className?: string;
}) {
  if (!token) return null;
  const Brand = BRAND_GLYPHS[token];
  if (Brand) {
    return <Brand aria-hidden="true" className={cn("size-4 shrink-0", className)} />;
  }
  const Glyph = LUCIDE_TOKENS[token as keyof typeof LUCIDE_TOKENS];
  if (!Glyph) return null;
  return <Glyph aria-hidden="true" className={cn("size-4 shrink-0", className)} />;
}

/**
 * Compact extension mark for the card provenance footer (14 px), header (20 px), and hover card (24 px).
 */
export function ExtensionMark({
  extensionId,
  extensionTitle,
  size = "xs",
  className,
}: {
  extensionId: string;
  extensionTitle: string;
  /** `xs` = 14 px bare mark for footers; `sm` = 24 px well for hover cards; `md` = 20 px header mark. */
  size?: "xs" | "sm" | "md";
  className?: string;
}) {
  const key = extensionId.trim().toLowerCase();
  const Brand = BRAND_GLYPHS[key];

  if (size === "sm") {
    if (key === "linear" || key === "github") {
      return (
        <MarketplaceEntryLogo
          className={className}
          entry={{ entry_id: key, name: extensionTitle }}
          size="sm"
        />
      );
    }
    if (Brand) {
      return (
        <span
          aria-hidden="true"
          className={cn(
            "inline-flex size-(--size-catalog-logo) shrink-0 items-center justify-center rounded-sm bg-surface-2 text-fg",
            className
          )}
        >
          <Brand className="size-3.5" />
        </span>
      );
    }
    return (
      <MarketplaceEntryLogo
        className={className}
        entry={{ entry_id: key, name: extensionTitle }}
        size="sm"
      />
    );
  }

  const sizeClass = size === "md" ? "size-5" : "size-3.5";
  if (Brand) {
    return (
      <Brand
        aria-hidden="true"
        className={cn(sizeClass, "shrink-0 text-muted-foreground", className)}
      />
    );
  }
  return <KindIcon className={cn(sizeClass, className)} icon={Blocks} size="xs" tone="muted" />;
}
