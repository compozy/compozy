/** Makes a body from the clothes of a person. */
import type { ReactNode } from "react";

import type { CharacterTones } from "../../contract";
import type { BodyDefinition, BodyDrawingProps, BodyId, BodyPose } from "../contract";
import { CollarBack, CollarFront, Person, PersonFront, Seated, type PersonLook } from "../kit";
import { personRig } from "../pose";
import { fixed, onMap } from "../ink";

export const TORSO =
  "M86 160Q88 144 120 144Q152 144 154 160L158 194Q159 209 144 209H96Q81 209 82 194Z";
export const NAVY = fixed("#4b5878");
export const BOOT = fixed("#8a5a3c");
export const CREAM = fixed("#fff3df");
export const RED = fixed("#e4504f");

export interface OutfitParts {
  id: BodyId;
  name: string;
  color: string;
  /** The person stands on a thing of this height. */
  lift?: number;
  limbs: (tones: CharacterTones) => PersonLook;
  torso: (props: BodyDrawingProps) => ReactNode;
  /** A cape, wings or a tank. It moves down with the person. */
  behind?: (props: BodyDrawingProps) => ReactNode;
  /** A thing on the ground, behind the person. It does not move. */
  ground?: (props: BodyDrawingProps) => ReactNode;
  /** The color of the simple collar. Without it, `neck` draws the front of the collar. */
  collar?: (tones: CharacterTones) => CharacterTones;
  /** Before the head: a special collar, a glass or a scarf. */
  neck?: (props: BodyDrawingProps) => ReactNode;
}

const lifted = (lift: number) => (lift ? `translate(0 ${-lift})` : undefined);

export function outfit(parts: OutfitParts): BodyDefinition {
  const { id, name, color, lift = 0, limbs, torso, behind, ground, collar, neck } = parts;
  const rig = (pose: BodyPose) => {
    const { chin, tilt, lamp } = personRig(pose);
    return {
      chin: { x: chin.x, y: chin.y - lift },
      tilt,
      lamp: { x: lamp.x, y: lamp.y - lift },
    };
  };
  function Back({ pose, tones: own }: BodyDrawingProps) {
    const tones = onMap(own);
    const props = { pose, tones };
    return (
      <>
        {ground?.(props)}
        <g transform={lifted(lift)}>
          <Person {...limbs(tones)} {...props} behind={behind?.(props)}>
            {torso(props)}
            <CollarBack tones={collar?.(tones) ?? tones} />
          </Person>
        </g>
      </>
    );
  }
  function Front({ pose, tones: own }: BodyDrawingProps) {
    const tones = onMap(own);
    return (
      <g transform={lifted(lift)}>
        <Seated pose={pose}>
          {collar ? <CollarFront tones={collar(tones)} /> : null}
          {neck?.({ pose, tones })}
        </Seated>
        <PersonFront {...limbs(tones)} pose={pose} />
      </g>
    );
  }
  return { id, name, color, rig, Back, Front };
}
