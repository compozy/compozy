/** The names of the families and the characters on the screen. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_looks";

import type { CatalogCharacterId } from "./catalog";
import type { AvatarFamily } from "./contract";

type Name = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const FAMILY_NAMES: Readonly<Record<AvatarFamily, Name>> = {
  robots: m.agent_looks_library_family_robots,
  monsters: m.agent_looks_library_family_monsters,
  animals: m.agent_looks_library_family_animals,
  people: m.agent_looks_library_family_people,
  gadgets: m.agent_looks_library_family_gadgets,
};

const CHARACTER_NAMES: Readonly<Record<CatalogCharacterId, Name>> = {
  "robots/magnet": m.agent_looks_library_robots_magnet,
  "robots/bolt": m.agent_looks_library_robots_bolt,
  "robots/pill": m.agent_looks_library_robots_pill,
  "robots/visor": m.agent_looks_library_robots_visor,
  "robots/tread": m.agent_looks_library_robots_tread,
  "robots/boom": m.agent_looks_library_robots_boom,
  "robots/dish": m.agent_looks_library_robots_dish,
  "robots/twig": m.agent_looks_library_robots_twig,
  "robots/dome": m.agent_looks_library_robots_dome,
  "robots/dial": m.agent_looks_library_robots_dial,
  "robots/buzz": m.agent_looks_library_robots_buzz,
  "robots/pail": m.agent_looks_library_robots_pail,
  "robots/hex": m.agent_looks_library_robots_hex,
  "robots/tee": m.agent_looks_library_robots_tee,
  "robots/kite": m.agent_looks_library_robots_kite,
  "robots/claw": m.agent_looks_library_robots_claw,
  "monsters/duo": m.agent_looks_library_monsters_duo,
  "monsters/fuzz": m.agent_looks_library_monsters_fuzz,
  "monsters/goo": m.agent_looks_library_monsters_goo,
  "monsters/boo": m.agent_looks_library_monsters_boo,
  "monsters/shroom": m.agent_looks_library_monsters_shroom,
  "monsters/snoop": m.agent_looks_library_monsters_snoop,
  "monsters/yeti": m.agent_looks_library_monsters_yeti,
  "monsters/ember": m.agent_looks_library_monsters_ember,
  "monsters/tusk": m.agent_looks_library_monsters_tusk,
  "monsters/rex": m.agent_looks_library_monsters_rex,
  "monsters/cactus": m.agent_looks_library_monsters_cactus,
  "monsters/storm": m.agent_looks_library_monsters_storm,
  "monsters/zog": m.agent_looks_library_monsters_zog,
  "monsters/pebble": m.agent_looks_library_monsters_pebble,
  "monsters/trio": m.agent_looks_library_monsters_trio,
  "monsters/jack": m.agent_looks_library_monsters_jack,
  "animals/cat": m.agent_looks_library_animals_cat,
  "animals/owl": m.agent_looks_library_animals_owl,
  "animals/frog": m.agent_looks_library_animals_frog,
  "animals/axolotl": m.agent_looks_library_animals_axolotl,
  "animals/bear": m.agent_looks_library_animals_bear,
  "animals/penguin": m.agent_looks_library_animals_penguin,
  "animals/rabbit": m.agent_looks_library_animals_rabbit,
  "animals/octopus": m.agent_looks_library_animals_octopus,
  "animals/elephant": m.agent_looks_library_animals_elephant,
  "animals/deer": m.agent_looks_library_animals_deer,
  "animals/sheep": m.agent_looks_library_animals_sheep,
  "animals/dog": m.agent_looks_library_animals_dog,
  "animals/lion": m.agent_looks_library_animals_lion,
  "animals/hedgehog": m.agent_looks_library_animals_hedgehog,
  "animals/parrot": m.agent_looks_library_animals_parrot,
  "animals/narwhal": m.agent_looks_library_animals_narwhal,
  "people/graduate": m.agent_looks_library_people_graduate,
  "people/top-bun": m.agent_looks_library_people_top_bun,
  "people/beanie": m.agent_looks_library_people_beanie,
  "people/afro": m.agent_looks_library_people_afro,
  "people/headscarf": m.agent_looks_library_people_headscarf,
  "people/flat-cap": m.agent_looks_library_people_flat_cap,
  "people/mohawk": m.agent_looks_library_people_mohawk,
  "people/braids": m.agent_looks_library_people_braids,
  "people/hard-hat": m.agent_looks_library_people_hard_hat,
  "people/headphones": m.agent_looks_library_people_headphones,
  "people/turban": m.agent_looks_library_people_turban,
  "people/ball-cap": m.agent_looks_library_people_ball_cap,
  "people/silver-curls": m.agent_looks_library_people_silver_curls,
  "people/chef": m.agent_looks_library_people_chef,
  "people/hood": m.agent_looks_library_people_hood,
  "people/beret": m.agent_looks_library_people_beret,
  "gadgets/telly": m.agent_looks_library_gadgets_telly,
  "gadgets/bulb": m.agent_looks_library_gadgets_bulb,
  "gadgets/tape": m.agent_looks_library_gadgets_tape,
  "gadgets/kettle": m.agent_looks_library_gadgets_kettle,
  "gadgets/lens": m.agent_looks_library_gadgets_lens,
  "gadgets/rocket": m.agent_looks_library_gadgets_rocket,
  "gadgets/toast": m.agent_looks_library_gadgets_toast,
  "gadgets/alarm": m.agent_looks_library_gadgets_alarm,
  "gadgets/floppy": m.agent_looks_library_gadgets_floppy,
  "gadgets/siren": m.agent_looks_library_gadgets_siren,
  "gadgets/pocket": m.agent_looks_library_gadgets_pocket,
  "gadgets/cog": m.agent_looks_library_gadgets_cog,
};

/** The name of a family of characters. */
export function familyName(id: AvatarFamily, locale: Locale): string {
  return FAMILY_NAMES[id]({}, { locale });
}

/** `undefined` for a character that this version does not have. */
export function characterName(id: string, locale: Locale): string | undefined {
  return Object.hasOwn(CHARACTER_NAMES, id)
    ? CHARACTER_NAMES[id as CatalogCharacterId]({}, { locale })
    : undefined;
}
