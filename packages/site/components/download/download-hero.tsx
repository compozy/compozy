"use client";
import * as m from "@compozy/i18n/messages/site_download";
import { sitePath } from "@/lib/site-locale";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** One clear action for this machine, with the app itself right underneath. */
import { Button, Logo, Tabs, TabsList, TabsTrigger, cn } from "@compozy/ui";
import { Check, Copy, Download, ExternalLink, TriangleAlert } from "@compozy/ui/icons";
import type { ComponentType, SVGProps } from "react";

import { ASSET } from "@/components/landing/assets";
import { useCopyFeedback } from "@/components/site/hooks/use-copy-feedback";
import { CONTAINER } from "@/components/site/layout";
import { H1, Lead, Plate, PrimaryCta, Small } from "@/components/site/primitives";
import type { DesktopRelease } from "@/lib/release/desktop-downloads";
import {
  hasWindowsDesktop,
  linuxDebItem,
  megabytes,
  offerFor,
  windowsCommandItem,
  type Choice,
  type HeroMode,
  type MacArch,
  type Platform,
} from "@/lib/release/download-offer";
import { AppleMark, LinuxMark, WindowsMark } from "./os-logos";

const PLATFORMS: ReadonlyArray<
  readonly [Platform, string, ComponentType<SVGProps<SVGSVGElement>>]
> = [
  ["macos", "macOS", AppleMark],
  ["linux", "Linux", LinuxMark],
  ["windows", "Windows", WindowsMark],
];

const LINK =
  "cursor-pointer bg-transparent p-0 text-[14px] text-fg underline decoration-fg/30 underline-offset-4 transition-colors hover:decoration-fg";

function Alternate({
  release,
  choice,
  onArch,
}: {
  release: DesktopRelease;
  choice: Choice;
  onArch: (arch: MacArch) => void;
}) {
  const locale = useSiteLocale();
  const { platform, arch } = choice;
  if (platform === "macos") {
    return (
      <Small className="text-[14px]">
        {arch === "arm64"
          ? m.site_download_intel({}, { locale })
          : m.site_download_silicon({}, { locale })}
        <button
          type="button"
          className={LINK}
          onClick={() => onArch(arch === "arm64" ? "x64" : "arm64")}
        >
          {arch === "arm64"
            ? m.site_download_build_intel({}, { locale })
            : m.site_download_build_apple({}, { locale })}
        </button>
      </Small>
    );
  }
  if (platform === "linux") {
    return (
      <Small className="text-[14px]">
        {m.site_download_package({}, { locale })}{" "}
        <a className={LINK} href={linuxDebItem(release).href}>
          {m.site_download_deb({}, { locale })}
        </a>
      </Small>
    );
  }
  return (
    <Small className="text-[14px]">
      {m.site_download_cli({}, { locale })}{" "}
      <a className={LINK} href={windowsCommandItem(release).href}>
        {m.site_download_zip({}, { locale })}
      </a>
    </Small>
  );
}

function Picker({
  platform,
  onPlatform,
}: {
  platform: Platform;
  onPlatform: (platform: Platform) => void;
}) {
  return (
    <Tabs value={platform} onValueChange={value => onPlatform(value as Platform)} className="gap-0">
      <TabsList className="h-auto gap-1 rounded-[14px] border border-site-light-100 bg-site-dark-400 p-1 backdrop-blur-md">
        {PLATFORMS.map(([id, label, Mark]) => (
          <TabsTrigger key={id} value={id} className="h-9 gap-2 rounded-[10px] px-3.5 text-[14px]">
            <span className="inline-flex items-center gap-2">
              <Mark className="size-3.5" />
              {label}
            </span>
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}

function CopyLink() {
  const locale = useSiteLocale();
  const copyLink = {
    idle: { label: m.site_download_copy({}, { locale }), Glyph: Copy },
    copied: { label: m.site_download_copied({}, { locale }), Glyph: Check },
    failed: { label: m.site_download_copy_failed({}, { locale }), Glyph: TriangleAlert },
  } as const;

  const { state, copy } = useCopyFeedback("https://compozy.com" + sitePath("/download", locale));
  const { label, Glyph } = copyLink[state];
  return (
    <Button
      size="cta-lg"
      variant="outline"
      aria-live="polite"
      data-copy-state={state}
      className="h-[52px] px-7 text-[15.5px] data-[copy-state=failed]:text-destructive"
      onClick={() => void copy()}
    >
      <Glyph />
      {label}
    </Button>
  );
}

interface HeroProps {
  mode: HeroMode;
  release: DesktopRelease;
  choice: Choice;
  onPlatform: (platform: Platform) => void;
  onArch: (arch: MacArch) => void;
}

function Actions({ mode, release, choice, onPlatform, onArch }: HeroProps) {
  const locale = useSiteLocale();
  if (mode === "mobile") {
    return (
      <div className="mt-9 flex min-h-[212px] flex-col items-center justify-center gap-4">
        <CopyLink />
        <Small className="text-[14px]">{m.site_download_mobile({}, { locale })}</Small>
      </div>
    );
  }
  if (mode === "unavailable" || release.status !== "ready") {
    return (
      <div className="mt-9 flex min-h-[212px] flex-col items-center justify-center gap-4">
        <PrimaryCta icon={ExternalLink} href={release.releaseUrl}>
          {m.site_download_latest_open({}, { locale })}
        </PrimaryCta>
        <Small className="text-[14px]">{m.site_download_github({}, { locale })}</Small>
      </div>
    );
  }
  const offer = offerFor(release, choice, locale);
  const windowsDesktopUnavailable = choice.platform === "windows" && !hasWindowsDesktop(release);
  const facts = [
    offer.item.name,
    offer.item.detail,
    offer.item.size === null ? null : megabytes(offer.item.size),
    release.tag,
  ].filter(Boolean);
  return (
    <div className="mt-9 flex min-h-[212px] flex-col items-center gap-5">
      <Picker platform={choice.platform} onPlatform={onPlatform} />
      {/* A listed file downloads in place; without one the button opens the release on GitHub. */}
      <PrimaryCta icon={Download} href={offer.item.href} download={offer.item.fileName !== null}>
        {offer.cta}
      </PrimaryCta>
      <p className="m-0 font-mono text-[13px] text-muted-foreground">{facts.join(" · ")}</p>
      {windowsDesktopUnavailable ? (
        <Small className="text-[14px]">{m.site_download_windows_missing({}, { locale })}</Small>
      ) : (
        <Alternate release={release} choice={choice} onArch={onArch} />
      )}
    </div>
  );
}

export function DownloadHero(props: HeroProps) {
  const locale = useSiteLocale();
  return (
    <section className="relative overflow-x-clip pb-40 md:pb-44">
      <Plate
        src={ASSET.plateWatch}
        className="inset-x-0 bottom-0 h-[300px] w-full opacity-70 [mask-image:linear-gradient(180deg,transparent,black_30%,black_55%,transparent)]"
        imageClassName="object-[50%_34%]"
      />
      <div
        className={cn(
          CONTAINER,
          "relative z-10 flex flex-col items-center pt-32 text-center md:pt-40"
        )}
      >
        <Logo variant="symbol" decorative className="size-[64px]" />
        <div className="mt-6 [&_h1]:md:text-[72px] [&_h1]:md:leading-[1.02]">
          <H1>{m.site_download_title({}, { locale })}</H1>
        </div>
        <Lead className="mt-5 max-w-[600px] md:text-[19px]">
          {hasWindowsDesktop(props.release)
            ? m.site_download_desktop({}, { locale })
            : m.site_download_standalone({}, { locale })}
        </Lead>
        <Actions {...props} />
      </div>
    </section>
  );
}
