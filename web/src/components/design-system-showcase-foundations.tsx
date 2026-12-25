import * as m from "@compozy/i18n/messages/design_showcase";
import { useLocale } from "@compozy/i18n/react";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Eyebrow,
  Logo,
  Pill,
  Section,
} from "@compozy/ui";

import { useComputedToken } from "@/hooks/use-computed-token";

import { SectionLink } from "./design-system-showcase-section-link";
import { sectionById } from "./design-system-showcase-sections";
import type { TokenGroup, TokenSwatch } from "./design-system-showcase-tokens";

export function FoundationsTokenSection({ groups }: { groups: TokenGroup[] }) {
  const locale = useLocale();

  return (
    <Section
      id="foundations"
      data-testid="section-foundations"
      label={
        <SectionLink section={sectionById("foundations", locale)}>
          {m.design_showcase_foundations_tokens({}, { locale })}
        </SectionLink>
      }
      right={<Pill mono>tokens.css · tokens-light.css</Pill>}
    >
      <div className="flex flex-col gap-6 pt-4">
        {groups.map(group => (
          <div
            key={group.id}
            data-testid={`token-group-${group.id}`}
            data-group={group.id}
            className="flex flex-col gap-3"
          >
            <header className="flex flex-wrap items-end justify-between gap-x-4 gap-y-1">
              <div className="min-w-0 flex-1 basis-60">
                <h3 className="text-item-title font-medium text-fg">{group.label}</h3>
                <p className="mt-0.5 text-small-body text-muted-foreground">{group.caption}</p>
              </div>
              <Eyebrow className="text-subtle">
                {(group.swatches.length === 1
                  ? m.design_showcase_token_one
                  : m.design_showcase_token_many)(
                  { count: group.swatches.length.toLocaleString(locale) },
                  { locale }
                )}
              </Eyebrow>
            </header>
            <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,12rem),1fr))] gap-3">
              {group.swatches.map(swatch => (
                <TokenCard key={swatch.token} swatch={swatch} />
              ))}
            </div>
          </div>
        ))}
      </div>
    </Section>
  );
}

function TokenCard({ swatch }: { swatch: TokenSwatch }) {
  // Read live, so the card shows what the active theme ships (light or dark).
  const value = useComputedToken(swatch.token);
  return (
    <article
      data-testid={`token-${swatch.token}`}
      data-token={swatch.token}
      data-kind={swatch.kind}
      className="flex min-w-0 flex-col gap-3 wrap-anywhere rounded-lg bg-card p-3 shadow-card"
    >
      <TokenPreview swatch={swatch} value={value} />
      <div className="flex flex-col gap-0.5">
        <Eyebrow className="text-subtle">{swatch.token}</Eyebrow>
        <span data-slot="token-value" className="font-mono text-eyebrow text-muted-foreground">
          {value}
        </span>
        {swatch.role ? (
          <span className="text-eyebrow text-muted-foreground">{swatch.role}</span>
        ) : null}
      </div>
    </article>
  );
}

function TokenPreview({ swatch, value }: { swatch: TokenSwatch; value: string }) {
  if (swatch.kind === "color") {
    return (
      <div
        aria-hidden="true"
        className="h-14 w-full rounded-md border border-line"
        style={{ backgroundColor: `var(${swatch.token})` }}
      />
    );
  }
  if (swatch.kind === "radius") {
    return (
      <div
        aria-hidden="true"
        className="flex h-14 w-full items-center justify-center bg-surface-2"
        style={{ borderRadius: `var(${swatch.token})` }}
      >
        <span className="font-mono text-eyebrow text-muted-foreground">{value}</span>
      </div>
    );
  }
  return (
    <div
      aria-hidden="true"
      className="flex min-h-14 w-full items-center justify-center rounded-md bg-surface-2 px-2 text-center"
    >
      <Eyebrow className="text-muted-foreground">{value}</Eyebrow>
    </div>
  );
}

export function TypographySection() {
  const locale = useLocale();

  return (
    <Section
      id="typography"
      data-testid="section-typography"
      label={
        <SectionLink section={sectionById("typography", locale)}>
          {m.design_showcase_foundations_typography({}, { locale })}
        </SectionLink>
      }
      right={<Pill mono>Figtree · Geist Mono</Pill>}
    >
      <div className="grid gap-3 pt-4 @2xl/showcase:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>{m.design_showcase_heading_figtree_15_500({}, { locale })}</CardTitle>
          </CardHeader>
          <CardContent className="flex min-w-0 flex-col gap-3 wrap-anywhere">
            <p className="text-heading font-medium tracking-tight">
              {m.design_showcase_runtime_sessions_overview({}, { locale })}
            </p>
            <p className="text-body text-muted-foreground">
              {m.design_showcase_body_figtree_13_5px_at_450({}, { locale })}
            </p>
            <p className="text-meta text-subtle">
              {m.design_showcase_meta_figtree_12_5px_for_captions_and_supporting({}, { locale })}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>{m.design_showcase_mono_wordmark({}, { locale })}</CardTitle>
          </CardHeader>
          <CardContent className="flex min-w-0 flex-col gap-3 wrap-anywhere">
            <Eyebrow className="text-muted-foreground">
              {m.design_showcase_eyebrow_figtree_12_500_0_005em({}, { locale })}
            </Eyebrow>
            <p className="font-mono text-meta text-fg">compozy · run_id_01hq8… · Geist Mono</p>
            <div className="flex flex-wrap items-center gap-3">
              <Logo variant="lettering" className="h-6 max-w-full text-fg" />
              <Pill tone="neutral" size="sm" className="border-line">
                Alpha
              </Pill>
            </div>
          </CardContent>
        </Card>
      </div>
    </Section>
  );
}
