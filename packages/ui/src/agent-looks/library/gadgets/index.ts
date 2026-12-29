import type { DrawingsOf } from "../../contract";
import { Cog } from "./cog";
import { Rocket, Siren } from "./duty";
import { Alarm, Bulb, Kettle, Toast } from "./home";
import { Floppy, Lens, Pocket, Tape, Telly } from "./media";

export const GADGETS: DrawingsOf<"gadgets"> = {
  "gadgets/telly": Telly,
  "gadgets/bulb": Bulb,
  "gadgets/tape": Tape,
  "gadgets/kettle": Kettle,
  "gadgets/lens": Lens,
  "gadgets/rocket": Rocket,
  "gadgets/toast": Toast,
  "gadgets/alarm": Alarm,
  "gadgets/floppy": Floppy,
  "gadgets/siren": Siren,
  "gadgets/pocket": Pocket,
  "gadgets/cog": Cog,
};
