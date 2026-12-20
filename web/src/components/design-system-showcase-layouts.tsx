import * as m from "@compozy/i18n/messages/design_showcase";
import { useLocale } from "@compozy/i18n/react";
import {
  Avatar,
  AvatarFallback,
  Button,
  CodeBlock,
  ListingRow,
  Pill,
  Section,
  ToolCallRow,
} from "@compozy/ui";
import { BoxesIcon } from "@compozy/ui/icons";

import { SectionLink } from "./design-system-showcase-section-link";
import { sectionById } from "./design-system-showcase-sections";

export function CodeAndChatSection() {
  const locale = useLocale();

  const sampleCode = `compozy start --workspace compozy-core
compozy session list --active`;

  return (
    <Section
      id="code-chat"
      data-testid="section-code-chat"
      label={
        <SectionLink section={sectionById("code-chat", locale)}>
          {m.design_showcase_code_chat({}, { locale })}
        </SectionLink>
      }
      right={
        <Pill mono tone="neutral">
          {m.design_showcase_session_shells({}, { locale })}
        </Pill>
      }
    >
      <div className="grid gap-4 pt-4 @2xl/showcase:grid-cols-2">
        <CodeBlock code={sampleCode} language="shell" showPrompt />
        <ToolCallRow toolName="read_file" preview="internal/daemon/daemon.go" status="running" />
      </div>
    </Section>
  );
}

export function ListingRowSection() {
  const locale = useLocale();

  return (
    <Section
      id="listing-row"
      data-testid="section-listing-row"
      label={<SectionLink section={sectionById("listing-row", locale)}>ListingRow</SectionLink>}
      right={<Pill mono>{m.design_showcase_inventory({}, { locale })}</Pill>}
    >
      <div className="overflow-hidden rounded-lg bg-card shadow-card">
        <ListingRow>
          <ListingRow.Link
            href="#listing-alpha"
            aria-label={m.design_showcase_open_alpha_delivery({}, { locale })}
          >
            <ListingRow.Icon>
              <BoxesIcon aria-hidden="true" className="size-4" />
            </ListingRow.Icon>
            <ListingRow.Main>
              <ListingRow.Name>
                <ListingRow.Title>alpha-delivery</ListingRow.Title>
                <Pill size="xs" tone="neutral">
                  {m.design_showcase_workspace({}, { locale })}
                </Pill>
                <ListingRow.Slug>v1.2.0</ListingRow.Slug>
              </ListingRow.Name>
              <ListingRow.Description>
                {m.design_showcase_ships_a_release_candidate_through_the_gate({}, { locale })}
              </ListingRow.Description>
              <ListingRow.Meta>
                <span className="font-mono text-micro text-subtle">
                  {m.design_showcase_3_inputs({}, { locale })}
                </span>
                <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
                <span>{m.design_showcase_iteration_cap_8({}, { locale })}</span>
              </ListingRow.Meta>
            </ListingRow.Main>
          </ListingRow.Link>
          <ListingRow.Trail>
            <Pill mono size="sm" tone="neutral">
              {m.design_showcase_delivery({}, { locale })}
            </Pill>
            <ListingRow.Stat>
              <ListingRow.Stat.Value>92%</ListingRow.Stat.Value>
              <ListingRow.Stat.Label>
                {m.design_showcase_12_runs_30d({}, { locale })}
              </ListingRow.Stat.Label>
            </ListingRow.Stat>
            <Button size="sm" type="button" variant="outline">
              {m.design_showcase_run({}, { locale })}
            </Button>
          </ListingRow.Trail>
        </ListingRow>
        <ListingRow selected>
          <ListingRow.Link
            href="#listing-beta"
            aria-label={m.design_showcase_open_beta_watch({}, { locale })}
          >
            <ListingRow.Icon>
              <Avatar shape="circle" size="sm">
                <AvatarFallback>OP</AvatarFallback>
              </Avatar>
            </ListingRow.Icon>
            <ListingRow.Main>
              <ListingRow.Name>
                <ListingRow.Title>@operator</ListingRow.Title>
                <Pill size="xs" tone="neutral">
                  {m.design_showcase_peer({}, { locale })}
                </Pill>
              </ListingRow.Name>
              <ListingRow.Description>
                {m.design_showcase_selected_row_uses_selected({}, { locale })}
              </ListingRow.Description>
              <ListingRow.Meta>
                <span>{m.design_showcase_2h_ago({}, { locale })}</span>
              </ListingRow.Meta>
            </ListingRow.Main>
          </ListingRow.Link>
          <ListingRow.Trail>
            <span className="text-eyebrow text-muted-foreground">
              {m.design_showcase_2h({}, { locale })}
            </span>
          </ListingRow.Trail>
        </ListingRow>
        <ListingRow>
          <ListingRow.Link
            href="#listing-gamma"
            aria-label={m.design_showcase_open_gamma({}, { locale })}
          >
            <ListingRow.Icon>
              <BoxesIcon aria-hidden="true" className="size-4" />
            </ListingRow.Icon>
            <ListingRow.Main>
              <ListingRow.Name mono>
                <ListingRow.Title>sessions/operator.token</ListingRow.Title>
              </ListingRow.Name>
              <ListingRow.Meta>
                <span>{m.design_showcase_updated_2h_ago({}, { locale })}</span>
              </ListingRow.Meta>
            </ListingRow.Main>
          </ListingRow.Link>
          <ListingRow.Trail>
            <Pill mono size="sm" tone="neutral">
              {m.design_showcase_sessions_badge({}, { locale })}
            </Pill>
          </ListingRow.Trail>
        </ListingRow>
      </div>
    </Section>
  );
}
