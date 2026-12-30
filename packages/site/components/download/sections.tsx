"use client";
import * as m from "@compozy/i18n/messages/site_download";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** After the hero: the first few minutes, the terminal route, and every package in the release. */
import { Tabs, TabsContent, TabsList, TabsTrigger, buttonVariants, cn } from "@compozy/ui";
import { ArrowUpRight, ChevronDown, Download } from "@compozy/ui/icons";

import { CONTAINER, FOCUS, HAIRLINE } from "@/components/site/layout";
import { Entrance, Reveal } from "@/components/site/motion";
import { H2, InstallCommand, Lead, Muted, Small, TextLink } from "@/components/site/primitives";
import type { DesktopRelease } from "@/lib/release/desktop-downloads";
import {
  commandGroups,
  desktopGroups,
  megabytes,
  type DownloadItem,
  type Platform,
} from "@/lib/release/download-offer";
import type { Locale } from "@compozy/i18n";
import { downloadNextSteps, firstRunSteps, installMethods } from "./content";

export function FirstRun({ platform }: { platform: Platform }) {
  const locale = useSiteLocale();
  return (
    <section className={cn("border-t", HAIRLINE)}>
      <div className={cn(CONTAINER, "py-20 md:py-24")}>
        <H2 size="sm">{m.site_download_after({}, { locale })}</H2>
        <ol className="m-0 mt-8 grid list-none gap-8 p-0 md:grid-cols-3">
          {firstRunSteps(locale)[platform].map((step, index) => (
            <li key={step.title} className="flex gap-4">
              <span className="font-mono text-[14px] text-subtle tabular-nums">{index + 1}</span>
              <div>
                <h3 className="m-0 text-[16px] font-medium text-fg">{step.title}</h3>
                <Muted className="mt-1.5">{step.body}</Muted>
              </div>
            </li>
          ))}
        </ol>
        <Muted className="mt-10">{m.site_download_agent({}, { locale })}</Muted>
        <nav
          aria-label={m.site_download_next_steps({}, { locale })}
          className={cn(
            "mt-10 flex flex-wrap items-center gap-x-7 gap-y-3 border-t pt-8",
            HAIRLINE
          )}
        >
          {downloadNextSteps(locale).map(step => (
            <TextLink key={step.href} href={step.href}>
              {step.label}
            </TextLink>
          ))}
        </nav>
      </div>
    </section>
  );
}

const TAB = "h-9 rounded-[10px] px-3.5 text-[14px]";

export function FromTheTerminal() {
  const locale = useSiteLocale();
  const methods = installMethods(locale);
  return (
    <section className={cn("border-t", HAIRLINE)}>
      <div
        className={cn(
          CONTAINER,
          "grid grid-cols-[minmax(0,1fr)] items-center gap-10 py-20 md:py-24 lg:grid-cols-[1fr_1.2fr] lg:gap-20"
        )}
      >
        <Reveal>
          <H2 size="sm">{m.site_download_terminal({}, { locale })}</H2>
          <Lead className="mt-4 max-w-[480px] md:text-[18px]">
            {m.site_download_command({}, { locale })}
          </Lead>
        </Reveal>
        <Reveal delay={0.1}>
          <div className="min-w-0 rounded-[22px] border border-site-light-120 bg-[#101010] p-2">
            <Tabs defaultValue="Installer" className="gap-0">
              <TabsList className="h-auto flex-wrap gap-1 border-b-0">
                {methods.map(item => (
                  <TabsTrigger key={item.id} value={item.id} className={TAB}>
                    {item.id === "Installer" ? m.site_download_installer({}, { locale }) : item.id}
                  </TabsTrigger>
                ))}
              </TabsList>
              {methods.map(item => (
                <TabsContent
                  key={item.id}
                  value={item.id}
                  keepMounted
                  className="min-w-0 p-5 pt-6 data-[hidden]:hidden"
                >
                  {/* Long commands scroll inside the box instead of breaking mid-URL. */}
                  <InstallCommand
                    command={item.command}
                    className="flex h-auto min-h-[52px] w-full justify-between rounded-[16px] py-2 [&_code]:flex-1 [&_code]:overflow-x-auto [&_code]:text-clip [&_code]:whitespace-nowrap [&_code]:[scrollbar-width:none]"
                  />
                  <Small className="mt-4">{item.note}</Small>
                </TabsContent>
              ))}
            </Tabs>
          </div>
        </Reveal>
      </div>
    </section>
  );
}

function Row({ item }: { item: DownloadItem }) {
  return (
    <li className={cn("border-t", HAIRLINE)}>
      <a
        href={item.href}
        className="group/row flex items-center gap-4 py-4 transition-colors hover:text-fg"
      >
        <span className="w-[150px] shrink-0 text-[15.5px] text-fg">
          {item.name} <span className="text-muted-foreground">· {item.detail}</span>
        </span>
        <span className="hidden min-w-0 flex-1 truncate font-mono text-[13px] text-subtle md:block">
          {item.fileName}
        </span>
        <span className="ml-auto shrink-0 font-mono text-[13px] text-muted-foreground">
          {item.size === null ? "" : megabytes(item.size)}
        </span>
        <Download
          aria-hidden
          className="size-4 shrink-0 text-subtle transition-colors group-hover/row:text-fg"
        />
      </a>
    </li>
  );
}

function Group({ label, note, items }: { label: string; note: string; items: DownloadItem[] }) {
  return (
    <div className="grid gap-3 py-7 md:grid-cols-[220px_minmax(0,1fr)] md:gap-10">
      <div>
        <h3 className="m-0 text-[17px] font-medium text-fg">{label}</h3>
        <Small className="mt-1">{note}</Small>
      </div>
      <ul className="m-0 list-none p-0 [&>li:first-child]:border-t-0 [&>li:first-child>a]:pt-0.5">
        {items.map(item => (
          <Row key={`${item.name}-${item.detail}`} item={item} />
        ))}
      </ul>
    </div>
  );
}

function releaseLinks(release: DesktopRelease, locale: Locale) {
  const ready = release.status === "ready" ? release : null;
  return [
    [m.site_download_notes({}, { locale }), release.releaseUrl],
    [m.site_download_checksums({}, { locale }), ready?.checksums?.url ?? release.releaseUrl],
    [m.site_download_signature({}, { locale }), ready?.signature?.url ?? release.releaseUrl],
    [m.site_download_releases({}, { locale }), "https://github.com/compozy/compozy/releases"],
  ] as const;
}

/** `releaseDate` is formatted on the server so the changelog parser stays out of the client bundle. */
export function AllDownloads({
  release,
  releaseDate,
}: {
  release: DesktopRelease;
  releaseDate: string | null;
}) {
  const locale = useSiteLocale();
  const desktop = desktopGroups(release, locale).filter(group => group.items.length > 0);
  const cli = commandGroups(release, locale).filter(group => group.items.length > 0);
  return (
    <section id="all-downloads">
      <div className={cn(CONTAINER, "pb-20 md:pb-24")}>
        <Entrance>
          <div className="flex flex-wrap items-baseline justify-between gap-4">
            <H2 size="sm">{m.site_download_all({}, { locale })}</H2>
            <p className="m-0 font-mono text-[14px] text-muted-foreground">
              {release.status === "ready"
                ? [release.tag, releaseDate].filter(Boolean).join(" · ")
                : m.site_download_latest({}, { locale })}
            </p>
          </div>
        </Entrance>
        <div className="mt-10 divide-y divide-site-light-080 border-y border-site-light-080">
          {desktop.map(group => (
            <Group
              key={`${group.label}-${group.note}`}
              label={group.label}
              note={group.note}
              items={group.items}
            />
          ))}
        </div>
        <div className="mt-8 flex flex-col gap-6">
          <div className="flex flex-wrap items-center justify-between gap-5">
            {cli.length > 0 ? (
              // Native disclosure keeps every command-line archive crawlable in the initial HTML.
              <details className="group/cli w-full">
                <summary
                  className={cn(
                    buttonVariants({ variant: "outline" }),
                    "w-fit cursor-pointer list-none [&::-webkit-details-marker]:hidden",
                    FOCUS
                  )}
                >
                  {m.site_download_packages({}, { locale })}
                  <ChevronDown
                    aria-hidden
                    className="transition-transform group-open/cli:rotate-180"
                  />
                </summary>
                <div className="mt-6 divide-y divide-site-light-080 border-y border-site-light-080">
                  {cli.map(group => (
                    <Group
                      key={`${group.label}-${group.note}`}
                      label={group.label}
                      note={group.note}
                      items={group.items}
                    />
                  ))}
                </div>
              </details>
            ) : null}
            <nav
              aria-label={m.site_download_files({}, { locale })}
              className="flex flex-wrap gap-x-6 gap-y-2"
            >
              {releaseLinks(release, locale).map(([label, href]) => (
                <a
                  key={label}
                  href={href}
                  className="inline-flex items-center gap-1 text-[14px] text-muted-foreground transition-colors hover:text-fg"
                >
                  {label} <ArrowUpRight aria-hidden className="size-3.5" />
                </a>
              ))}
            </nav>
          </div>
        </div>
      </div>
    </section>
  );
}
