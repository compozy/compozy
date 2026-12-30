import * as m from "@compozy/i18n/messages/site_landing_examples";
import type { Locale } from "@compozy/i18n";
/** Proof: the jobs it takes over, the people running it, how you supervise, how agents hand off. */
import { cn } from "@compozy/ui";
import {
  CalendarClock,
  CircleDot,
  GitBranch,
  GitPullRequest,
  Hand,
  ListChecks,
  Monitor,
  Package,
  Scale,
  Search,
  Star,
  Users,
  Workflow,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import Image from "next/image";

import { ASSET } from "@/components/landing/assets";
import { HREF, QUOTES } from "@/components/landing/content";
import { DetailPanels } from "@/components/landing/detail-panels";
import { LiveCount, LiveStars } from "@/components/landing/live-count";
import { CONTAINER, FOCUS, HAIRLINE, SHOT_SIZES } from "@/components/site/layout";
import { Reveal, ScrollWords } from "@/components/site/motion";
import {
  H2,
  H3,
  LandingEyebrow,
  Lead,
  Muted,
  Plate,
  ProductWindow,
  Small,
  TextLink,
  type Icon,
} from "@/components/site/primitives";
import Link from "@/components/site/site-link";

const examplesFor = (
  locale: Locale
): ReadonlyArray<{
  lane: string;
  icon: Icon;
  title: string;
  body: string;
  art: string;
  span: string;
}> => [
  {
    lane: "Dev",
    icon: CircleDot,
    title: m.site_landing_examples_triage({}, { locale }),
    body: m.site_landing_examples_triage_body({}, { locale }),
    art: ASSET.ucTriage,
    span: "lg:col-span-7",
  },
  {
    lane: "Dev",
    icon: GitBranch,
    title: m.site_landing_examples_spec({}, { locale }),
    body: m.site_landing_examples_spec_body({}, { locale }),
    art: ASSET.ucSpec,
    span: "lg:col-span-5",
  },
  {
    lane: "Dev",
    icon: Search,
    title: m.site_landing_examples_review({}, { locale }),
    body: m.site_landing_examples_review_body({}, { locale }),
    art: ASSET.ucReview,
    span: "lg:col-span-5",
  },
  {
    lane: "Ops",
    icon: CalendarClock,
    title: m.site_landing_examples_summary({}, { locale }),
    body: m.site_landing_examples_summary_body({}, { locale }),
    art: ASSET.ucBrief,
    span: "lg:col-span-7",
  },
  {
    lane: "Ops",
    icon: ListChecks,
    title: m.site_landing_examples_release({}, { locale }),
    body: m.site_landing_examples_release_body({}, { locale }),
    art: ASSET.ucClaims,
    span: "lg:col-span-7",
  },
  {
    lane: "Ops",
    icon: Hand,
    title: m.site_landing_examples_sensitive({}, { locale }),
    body: m.site_landing_examples_sensitive_body({}, { locale }),
    art: ASSET.ucGate,
    span: "lg:col-span-5",
  },
];

export function UseCases({ locale = "en" }: { locale?: Locale }) {
  return (
    <section id="use-cases" className="relative py-24 md:py-40">
      <div className={CONTAINER}>
        <div className="mx-auto max-w-[920px] text-center">
          <Reveal>
            <LandingEyebrow>{m.site_landing_examples_use_cases({}, { locale })}</LandingEyebrow>
          </Reveal>
          <H2>
            <ScrollWords text={m.site_landing_examples_work({}, { locale })} />
          </H2>
        </div>
        <div className="mt-16 grid gap-4 md:mt-24 lg:grid-cols-12">
          {examplesFor(locale).map((item, index) => (
            <Reveal key={item.title} delay={index * 0.05} className={item.span}>
              <article className="group relative h-[420px] overflow-hidden rounded-[22px] border border-site-light-090 bg-black">
                <Image
                  src={item.art}
                  alt=""
                  aria-hidden
                  fill
                  sizes="(min-width: 1280px) 700px, (min-width: 1024px) 58vw, 100vw"
                  draggable={false}
                  className="object-cover opacity-85 transition-transform duration-[1400ms] ease-out group-hover:scale-110"
                />
                <div
                  aria-hidden
                  className="absolute inset-0 bg-[linear-gradient(180deg,rgba(10,10,10,0)_30%,rgba(10,10,10,0.92)_78%)]"
                />
                <div className="relative flex h-full flex-col justify-between p-7 md:p-8">
                  <p className="m-0 inline-flex w-fit items-center gap-2 rounded-pill border border-site-light-150 bg-site-dark-450 py-1.5 pr-3.5 pl-2.5 font-mono text-[12.5px] text-fg backdrop-blur-md">
                    <item.icon className="size-3.5 text-brand-strong" aria-hidden />
                    {item.lane}
                  </p>
                  <div className="max-w-[520px]">
                    <H3>{item.title}</H3>
                    <Muted className="mt-3 text-fg/75">{item.body}</Muted>
                  </div>
                </div>
              </article>
            </Reveal>
          ))}
        </div>
        <div className="mt-10 flex justify-center">
          <TextLink href={HREF.scenarios}>
            {m.site_landing_examples_explore_use_cases({}, { locale })}
          </TextLink>
        </div>
      </div>
    </section>
  );
}

const QUOTE_STYLE = [
  "lg:col-span-5 bg-[linear-gradient(45deg,#1f87fc,#1df0d7_70%,#b5faf6)] text-[#0a0a0a]",
  "lg:col-span-7 bg-[#2448e6] text-white",
  "lg:col-span-12 border border-site-light-100 bg-[#111] text-fg",
];

const statsFor = (
  locale: Locale
): ReadonlyArray<{ icon: Icon; value: ReactNode; label: string; href?: string }> => [
  { icon: Star, value: <LiveStars />, label: m.site_landing_examples_github({}, { locale }) },
  { icon: Scale, value: "MIT", label: m.site_landing_examples_license({}, { locale }) },
  {
    icon: Package,
    value: null,
    label: m.site_landing_examples_releases({}, { locale }),
    href: HREF.changelog,
  },
  { icon: Monitor, value: "Local-first", label: "" },
];

/** `releases` is the count of published releases, `null` when GitHub is unavailable. */
export function Community({
  releases,
  locale = "en",
}: {
  releases: number | null;
  locale?: Locale;
}) {
  return (
    <section id="community" className={cn("relative border-t py-24 md:py-40", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="text-center">
          <Reveal>
            <LandingEyebrow icon={Users}>
              {m.site_landing_examples_community({}, { locale })}
            </LandingEyebrow>
          </Reveal>
          <H2>
            <ScrollWords text={m.site_landing_examples_developers({}, { locale })} />
          </H2>
          <Small className="mt-5">{m.site_landing_examples_beta({}, { locale })}</Small>
        </div>
        <div className="mt-16 grid gap-4 md:mt-20 lg:grid-cols-12">
          {QUOTES.map(([quote, author], index) => (
            <Reveal key={author} delay={index * 0.08} className={QUOTE_STYLE[index].split(" ")[0]}>
              <figure
                className={cn(
                  "m-0 flex h-full min-h-[300px] flex-col justify-between rounded-[22px] p-8 md:p-10",
                  QUOTE_STYLE[index].split(" ").slice(1).join(" ")
                )}
              >
                {/* The quotes are in English in each locale. */}
                <blockquote
                  lang="en"
                  className="m-0 font-display text-[32px]/[1.1] tracking-[-0.025em] md:text-[46px]/[1.06]"
                >
                  “{quote}”
                </blockquote>
                <figcaption className="mt-8 text-[15px] opacity-75">{author}</figcaption>
              </figure>
            </Reveal>
          ))}
        </div>
        <ul
          className={cn(
            "m-0 mt-4 grid list-none grid-cols-2 overflow-hidden rounded-[22px] border p-0 lg:grid-cols-4",
            HAIRLINE
          )}
        >
          {statsFor(locale).map(stat => {
            const content = (
              <>
                <stat.icon className="size-6 text-brand-strong" aria-hidden />
                <p className="m-0 font-display text-[40px]/[1] tracking-[-0.03em] text-fg md:text-[52px]/[1]">
                  {stat.value === null ? <LiveCount value={releases} /> : stat.value}
                  {stat.label ? (
                    <span className="ml-2.5 align-baseline font-sans text-[18px] tracking-normal text-muted-foreground md:text-[20px]">
                      {stat.label}
                    </span>
                  ) : null}
                </p>
              </>
            );
            return (
              <li
                key={stat.label || String(stat.value)}
                className="flex flex-col border-site-light-080 not-last:border-r"
              >
                {stat.href ? (
                  <Link
                    href={stat.href}
                    className={cn(
                      "flex h-full flex-col gap-4 px-4 py-8 transition-colors hover:bg-site-light-030 sm:px-7",
                      FOCUS
                    )}
                  >
                    {content}
                  </Link>
                ) : (
                  <div className="flex flex-col gap-4 px-4 py-8 sm:px-7">{content}</div>
                )}
              </li>
            );
          })}
        </ul>
      </div>
    </section>
  );
}

export function Supervise({ locale = "en" }: { locale?: Locale }) {
  return (
    <section id="supervise" className={cn("relative border-t py-24 md:py-44", HAIRLINE)}>
      <div className={CONTAINER}>
        <div className="mx-auto max-w-[900px] text-center">
          <Reveal>
            <LandingEyebrow>{m.site_landing_examples_supervise({}, { locale })}</LandingEyebrow>
          </Reveal>
          <H2 size="lg">
            <ScrollWords text={m.site_landing_examples_details({}, { locale })} />
          </H2>
          <Reveal>
            <Lead className="mx-auto max-w-[760px]">
              {m.site_landing_examples_status({}, { locale })}
            </Lead>
          </Reveal>
        </div>
        <Reveal className="mt-14 md:mt-20">
          <DetailPanels />
        </Reveal>
        <div className="mt-10 flex justify-center">
          <TextLink href={HREF.sessions}>
            {m.site_landing_examples_sessions_docs({}, { locale })}
          </TextLink>
        </div>
      </div>
    </section>
  );
}

const orchestrationNotes = (locale: Locale): ReadonlyArray<{ icon: Icon; text: string }> => [
  { icon: GitBranch, text: m.site_landing_examples_worktrees({}, { locale }) },
  {
    icon: GitPullRequest,
    text: m.site_landing_examples_branch({}, { locale }),
  },
  { icon: Workflow, text: m.site_landing_examples_handoff({}, { locale }) },
];

export function Orchestrate({ locale = "en" }: { locale?: Locale }) {
  return (
    <section
      id="orchestrate"
      className={cn("relative overflow-x-clip border-t py-24 md:py-44", HAIRLINE)}
    >
      <Plate
        src={ASSET.plateBranch}
        sizes="(min-width: 1024px) 64vw, 100vw"
        className="top-0 right-0 h-[900px] w-[64%] opacity-90 [mask-image:linear-gradient(90deg,transparent,black_48%),linear-gradient(180deg,black_55%,transparent)] [mask-composite:intersect]"
      />
      <div className={cn(CONTAINER, "relative")}>
        <div className="max-w-[820px]">
          <Reveal>
            <LandingEyebrow icon={Workflow}>
              {m.site_landing_examples_orchestrate({}, { locale })}
            </LandingEyebrow>
          </Reveal>
          <H2 size="lg">
            <ScrollWords text={m.site_landing_examples_handoff_title({}, { locale })} />
          </H2>
          <Reveal>
            <Lead className="max-w-[680px]">
              {m.site_landing_examples_subagents({}, { locale })}
            </Lead>
          </Reveal>
        </div>
        <Reveal className="mt-14 md:mt-20">
          <ProductWindow>
            <Image
              src={ASSET.subagents}
              alt={m.site_landing_examples_subagents_alt({}, { locale })}
              fill
              sizes={SHOT_SIZES}
              draggable={false}
              className="object-cover"
            />
          </ProductWindow>
        </Reveal>
        <div className="mt-10 grid gap-8 md:grid-cols-3">
          {orchestrationNotes(locale).map(note => (
            <Reveal key={note.text}>
              <note.icon className="size-5 text-brand-strong" aria-hidden />
              <p className="m-0 mt-3 text-[17px]/[1.4] text-fg/85">{note.text}</p>
            </Reveal>
          ))}
        </div>
        <div className="mt-10">
          <TextLink href={HREF.worktrees}>
            {m.site_landing_examples_worktrees_docs({}, { locale })}
          </TextLink>
        </div>
      </div>
    </section>
  );
}
