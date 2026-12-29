/** Makes a drawing with a margin out of a drawing without one. */
import { createElement } from "react";

import type { CharacterDefinition } from "../../contract";
import { InsetDrawing } from "./kit";

export const inset =
  (Drawing: CharacterDefinition["Drawing"]): CharacterDefinition["Drawing"] =>
  props =>
    createElement(InsetDrawing, { ...props, Drawing });
