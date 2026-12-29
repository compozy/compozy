/** The names of the groups and the bodies on the screen. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_looks";

import type { CatalogBodyId } from "../catalog";
import type { BodyGroup } from "./contract";

type Name = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const GROUP_NAMES: Readonly<Record<BodyGroup, Name>> = {
  outfits: m.agent_looks_library_group_outfits,
  rides: m.agent_looks_library_group_rides,
  odd: m.agent_looks_library_group_odd,
};

const BODY_NAMES: Readonly<Record<CatalogBodyId, Name>> = {
  "outfits/hoodie": m.agent_looks_library_outfits_hoodie,
  "outfits/overalls": m.agent_looks_library_outfits_overalls,
  "outfits/hero": m.agent_looks_library_outfits_hero,
  "outfits/wizard": m.agent_looks_library_outfits_wizard,
  "outfits/knight": m.agent_looks_library_outfits_knight,
  "outfits/dino": m.agent_looks_library_outfits_dino,
  "outfits/astronaut": m.agent_looks_library_outfits_astronaut,
  "outfits/bee": m.agent_looks_library_outfits_bee,
  "outfits/diver": m.agent_looks_library_outfits_diver,
  "outfits/ninja": m.agent_looks_library_outfits_ninja,
  "outfits/skater": m.agent_looks_library_outfits_skater,
  "outfits/king": m.agent_looks_library_outfits_king,
  "rides/saucer": m.agent_looks_library_rides_saucer,
  "rides/walker": m.agent_looks_library_rides_walker,
  "rides/duck": m.agent_looks_library_rides_duck,
  "rides/rocket": m.agent_looks_library_rides_rocket,
  "rides/submarine": m.agent_looks_library_rides_submarine,
  "rides/rover": m.agent_looks_library_rides_rover,
  "rides/unicycle": m.agent_looks_library_rides_unicycle,
  "odd/box": m.agent_looks_library_odd_box,
  "odd/pot": m.agent_looks_library_odd_pot,
  "odd/snail": m.agent_looks_library_odd_snail,
  "odd/ghost": m.agent_looks_library_odd_ghost,
  "odd/spring": m.agent_looks_library_odd_spring,
  "odd/teacup": m.agent_looks_library_odd_teacup,
  "odd/cloud": m.agent_looks_library_odd_cloud,
  "odd/crab": m.agent_looks_library_odd_crab,
  "odd/cone": m.agent_looks_library_odd_cone,
};

/** The name of a group of bodies. */
export function bodyGroupName(id: BodyGroup, locale: Locale): string {
  return GROUP_NAMES[id]({}, { locale });
}

/** `undefined` for a body that this version does not have. */
export function bodyName(id: string, locale: Locale): string | undefined {
  return Object.hasOwn(BODY_NAMES, id)
    ? BODY_NAMES[id as CatalogBodyId]({}, { locale })
    : undefined;
}
