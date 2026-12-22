import type { StyleProp, ViewStyle } from "react-native";
import Svg, { Circle, G, Path } from "react-native-svg";

import type { FaceMarks } from "./agent-face-marks";

export interface FaceFigureProps {
  /** The shapes that `blobatar` draws in a box of 100 by 100. */
  face: Pick<FaceMarks, "marks" | "transform">;
  /** Width and height in points. */
  size: number;
  style?: StyleProp<ViewStyle>;
}

/** Draws the shapes of one generated face. It has no name for screen readers: the caller owns it. */
export function FaceFigure({ face, size, style }: FaceFigureProps) {
  const shapes = face.marks.map((mark, index) =>
    mark.kind === "path" ? (
      // The marks of one face never change order.
      <Path key={index} d={mark.d} fill={mark.fill} />
    ) : (
      <Circle key={index} cx={mark.cx} cy={mark.cy} r={mark.r} fill={mark.fill} />
    )
  );
  return (
    <Svg width={size} height={size} viewBox="0 0 100 100" style={style}>
      {face.transform ? <G transform={face.transform}>{shapes}</G> : shapes}
    </Svg>
  );
}
