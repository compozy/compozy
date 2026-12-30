import * as m from "@compozy/i18n/messages/site_marketplace_sources";
import type { Locale } from "@compozy/i18n";
/** After the catalog: how it reaches the agents, where else it can come from, and how to publish. */
import { Pill, cn } from "@compozy/ui";
import { CheckCircle2, Eye, FolderGit2, GitPullRequest, Search } from "@compozy/ui/icons";
import Link from "@/components/site/site-link";

import marketplace from "@/components/marketplace/assets/app-marketplace.jpg";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { Reveal } from "@/components/site/motion";
import {
  H2,
  InstallCommand,
  Lead,
  Muted,
  SecondaryCta,
  Shot,
  type Icon,
} from "@/components/site/primitives";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { ADD_SOURCE_COMMAND } from "@/lib/marketplace-catalog";
import { siteConfig } from "@/lib/site-config";

const CONTRIBUTION_GUIDE_URL = `${siteConfig.repoUrl}/tree/main/catalog`;

const steps = (locale: Locale): ReadonlyArray<readonly [Icon, string, string]> => [
  [
    Search,
    m.site_marketplace_sources_find({}, { locale }),
    m.site_marketplace_sources_catalog({}, { locale }),
  ],
  [
    Eye,
    m.site_marketplace_sources_what({}, { locale }),
    m.site_marketplace_sources_details({}, { locale }),
  ],
  [
    CheckCircle2,
    m.site_marketplace_sources_once({}, { locale }),
    m.site_marketplace_sources_manage({}, { locale }),
  ],
];

export function FromTheApp({ locale = "en" }: { locale?: Locale }) {
  return (
    <section className={cn("border-t", HAIRLINE)}>
      <div className={cn(CONTAINER, "py-28")}>
        <Reveal className="text-center">
          <H2 size="md">{m.site_marketplace_sources_add({}, { locale })}</H2>
        </Reveal>
        <Reveal delay={0.08} className="mt-14">
          <Shot src={marketplace.src} alt={m.site_marketplace_sources_shot({}, { locale })} />
        </Reveal>
        <ul className="m-0 mt-14 grid list-none gap-10 p-0 md:grid-cols-3">
          {steps(locale).map(([Glyph, title, body]) => (
            <li key={title}>
              <Glyph aria-hidden className="size-5 text-brand-strong" />
              <p className="m-0 mt-4 text-[18px] font-medium text-fg">{title}</p>
              <Muted className="mt-1.5">{body}</Muted>
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

interface SourceRow {
  name: string;
  body: string;
  href?: string;
}

const sources = (locale: Locale): SourceRow[] => [
  {
    name: m.site_marketplace_sources_compozy({}, { locale }),
    body: m.site_marketplace_sources_curated({}, { locale }),
  },
  {
    name: m.site_marketplace_sources_claude({}, { locale }),
    body: m.site_marketplace_sources_anthropic({}, { locale }),
  },
  {
    name: m.site_marketplace_sources_codex({}, { locale }),
    body: m.site_marketplace_sources_openai({}, { locale }),
  },
];

/** The draft's copy per bundled extension; names and links come from the bundled loader. */
function included(locale: Locale): SourceRow[] {
  const INCLUDED_COPY: Record<string, string> = {
    "spec-cycle": m.site_marketplace_sources_spec({}, { locale }),
    "open-design": m.site_marketplace_sources_design({}, { locale }),
    "forge-github": m.site_marketplace_sources_github({}, { locale }),
    swarm: m.site_marketplace_sources_swarm({}, { locale }),
  };

  return [
    ...bundledExtensions.map(extension => ({
      name: extension.displayName,
      body: INCLUDED_COPY[extension.name] ?? extension.description,
      href: extension.path,
    })),
    {
      name: m.site_marketplace_sources_skill({}, { locale }),
      body: m.site_marketplace_sources_operate({}, { locale }),
      href: "/docs/extensions",
    },
  ];
}
function Rows({ rows }: { rows: readonly SourceRow[] }) {
  return (
    <ul className="m-0 mt-8 list-none p-0">
      {rows.map(row => (
        <li key={row.name} className={cn("border-t py-4", HAIRLINE)}>
          <p className="m-0 text-[16px] font-medium text-fg">
            {row.href ? (
              <Link
                href={row.href}
                className="underline-offset-4 outline-none hover:underline focus-visible:underline"
              >
                {row.name}
              </Link>
            ) : (
              row.name
            )}
          </p>
          <Muted className="mt-0.5">{row.body}</Muted>
        </li>
      ))}
    </ul>
  );
}

export function SourcesAndIncluded({ locale = "en" }: { locale?: Locale }) {
  return (
    <section className={cn("border-t", HAIRLINE)}>
      <div className={cn(CONTAINER, "grid gap-16 py-28 lg:grid-cols-2 lg:gap-20")}>
        <Reveal>
          <H2 className="text-[24px]/[1.15] md:text-[30px]/[1.12]">
            {m.site_marketplace_sources_sources({}, { locale })}
          </H2>
          <Rows rows={sources(locale)} />
          <div className="mt-8">
            <p className="m-0 flex items-center gap-2.5 text-[16px] font-medium text-fg">
              <FolderGit2 aria-hidden className="size-4 text-subtle" />{" "}
              {m.site_marketplace_sources_own({}, { locale })}
              <Pill size="xs" form="hollow">
                {m.site_marketplace_sources_experimental({}, { locale })}
              </Pill>
            </p>
            <Muted className="mt-1.5 mb-4">{m.site_marketplace_sources_repo({}, { locale })}</Muted>
            <InstallCommand
              command={ADD_SOURCE_COMMAND}
              className="flex h-auto min-h-[52px] w-full justify-between rounded-[16px] py-2 [&_code]:flex-1 [&_code]:whitespace-normal [&_code]:[overflow-wrap:anywhere]"
            />
          </div>
        </Reveal>
        <div id="included" className="scroll-mt-24">
          <Reveal delay={0.1}>
            <H2 className="text-[24px]/[1.15] md:text-[30px]/[1.12]">
              {m.site_marketplace_sources_included({}, { locale })}
            </H2>
            <Rows rows={included(locale)} />
            <Muted className="mt-6">{m.site_marketplace_sources_nothing({}, { locale })}</Muted>
          </Reveal>
        </div>
      </div>
    </section>
  );
}

export function Publish({ locale = "en" }: { locale?: Locale }) {
  return (
    <section className={cn("border-t", HAIRLINE)}>
      <div
        className={cn(
          CONTAINER,
          "flex flex-col items-start gap-8 py-24 md:flex-row md:items-center md:justify-between"
        )}
      >
        <div className="max-w-[640px]">
          <H2 size="sm">{m.site_marketplace_sources_publish({}, { locale })}</H2>
          <Lead className="mt-4">{m.site_marketplace_sources_validate({}, { locale })}</Lead>
        </div>
        <SecondaryCta icon={GitPullRequest} href={CONTRIBUTION_GUIDE_URL}>
          {m.site_marketplace_sources_guide({}, { locale })}
        </SecondaryCta>
      </div>
    </section>
  );
}
