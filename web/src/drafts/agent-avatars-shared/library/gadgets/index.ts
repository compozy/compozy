import type { CharacterDefinition } from "../../contract";
import { AMBER, BROWN, PINK } from "../swatches";
import { Cog } from "./cog";
import { Rocket, Siren } from "./duty";
import { Alarm, Bulb, Kettle, Toast } from "./home";
import { Floppy, Lens, Pocket, Tape, Telly } from "./media";

export const GADGETS: readonly CharacterDefinition[] = [
  { id: "gadgets/telly", name: "Telly", color: "#2fa79b", Drawing: Telly },
  { id: "gadgets/bulb", name: "Bulb", color: "#f6c945", Drawing: Bulb },
  { id: "gadgets/tape", name: "Tape", color: "#8674e6", Drawing: Tape },
  { id: "gadgets/kettle", name: "Kettle", color: "#58b07a", Drawing: Kettle },
  { id: "gadgets/lens", name: "Lens", color: "#e878a8", Drawing: Lens },
  { id: "gadgets/rocket", name: "Rocket", color: "#7cc4ea", avoidColors: [PINK], Drawing: Rocket },
  {
    id: "gadgets/toast",
    name: "Toast",
    color: "#f08a6c",
    avoidColors: [AMBER, BROWN],
    Drawing: Toast,
  },
  { id: "gadgets/alarm", name: "Alarm", color: "#7fd1ae", Drawing: Alarm },
  { id: "gadgets/floppy", name: "Floppy", color: "#5a6b9c", Drawing: Floppy },
  { id: "gadgets/siren", name: "Siren", color: "#ece3d2", Drawing: Siren },
  { id: "gadgets/pocket", name: "Pocket", color: "#c4bfd0", Drawing: Pocket },
  { id: "gadgets/cog", name: "Cog", color: "#c98a4b", Drawing: Cog },
];
