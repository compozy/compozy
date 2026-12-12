import { CircleDot } from "@compozy/ui/icons";

import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
  Button,
  Pill,
} from "@compozy/ui";

import type { ExtensionEntry } from "../types";
import { openProfileDialog, ProfileGlyph } from "@/systems/profiles";

export function ExtensionDeclaredProfiles({ extension }: { extension: ExtensionEntry }) {
  const profiles = extension.declared_profiles ?? [];
  const placements = extension.placements ?? [];
  const dormant = extension.dormant_placements ?? [];
  if (profiles.length === 0 && placements.length === 0) return null;

  return (
    <div className="divide-y divide-line-soft" data-testid="extension-declared-profiles">
      {profiles.map(profile => (
        <div
          className="flex min-h-11 flex-wrap items-center gap-x-2.5 gap-y-1.5 px-4 py-2.5"
          key={profile.name}
        >
          <ProfileGlyph
            decorative
            name={profile.name}
            needsSetup={profile.needs_setup === true}
            size="sm"
          />
          <span className="min-w-0 flex-1 basis-24 wrap-anywhere text-body text-fg">
            {profile.name}
          </span>
          {!profile.exists ? (
            <Pill form="plain" tone="info">
              <Pill.Dot />
              Dormant
            </Pill>
          ) : null}
          {profile.needs_setup ? (
            <Pill form="plain" tone="warning">
              <Pill.Dot />
              Needs setup
            </Pill>
          ) : null}
        </div>
      ))}

      {dormant.map(placement => (
        <div
          className="flex min-h-11 flex-wrap items-center gap-x-2.5 gap-y-1.5 px-4 py-2.5"
          data-testid={`extension-dormant-${placement.profile}`}
          key={`${placement.kind}:${placement.resource}:${placement.profile}`}
        >
          <CircleDot aria-hidden="true" className="size-3.5 shrink-0 text-info" />
          <span className="min-w-0 flex-1 basis-28 wrap-anywhere text-small-body text-muted-foreground">
            {placement.resource} · {placement.profile}
          </span>
          <Button
            onClick={() =>
              openProfileDialog({ flow: "create", profile: placement.profile || undefined })
            }
            size="sm"
            type="button"
            variant="neutral"
          >
            Create profile
          </Button>
        </div>
      ))}

      {placements.length > 0 ? (
        <Accordion className="px-4" defaultValue={[]}>
          <AccordionItem value="placements">
            <AccordionTrigger className="text-eyebrow text-muted-foreground">
              Placement matrix
            </AccordionTrigger>
            <AccordionContent>
              <dl className="divide-y divide-line-soft pb-2">
                {placements.map(placement => (
                  <div
                    className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,8rem),1fr))] gap-x-3 gap-y-1 wrap-anywhere py-2 text-eyebrow"
                    key={`${placement.kind}:${placement.resource}:${placement.profile ?? "global"}`}
                  >
                    <dt className="min-w-0 text-fg">
                      {placement.kind} · {placement.resource}
                    </dt>
                    <dd className="text-muted-foreground">{placement.profile || "Machine-wide"}</dd>
                  </div>
                ))}
              </dl>
            </AccordionContent>
          </AccordionItem>
        </Accordion>
      ) : null}
    </div>
  );
}
