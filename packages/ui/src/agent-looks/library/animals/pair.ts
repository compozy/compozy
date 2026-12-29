/** A pair is one drawing and its mirror. */

export const LEFT_AND_RIGHT = [
  { side: -1, mirror: undefined },
  { side: 1, mirror: "translate(120 0) scale(-1 1)" },
] as const;

/** The shade of the right part, when a pair is one drawing and its mirror. */
export const pairMove = (side: number) => ({ x: side < 0 ? -5 : 5, y: -5 });
