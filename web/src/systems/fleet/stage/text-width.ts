/** Width of interface text in pixels. The letters are measured once. */
const widths = new Map<string, number>();
let context: CanvasRenderingContext2D | null = null;

export const fontOf = (size: number) =>
  `500 ${size}px ${getComputedStyle(document.body).fontFamily}`;

export function textWidth(text: string, size: number): number {
  const key = `${size}:${text}`;
  const known = widths.get(key);
  if (known !== undefined) return known;
  context ??= document.createElement("canvas").getContext("2d");
  if (!context) return text.length * size;
  context.font = fontOf(size);
  const { width } = context.measureText(text);
  // Another font measures until the interface font is here. That width is only an estimate.
  if (document.fonts.check(context.font)) widths.set(key, width);
  return width;
}
