import { Eraser, MousePointerClick, Pencil, Square } from "@compozy/ui/icons";

export const targetNames = ["PayButton", "OrderTotal", "ShippingAddress", "OrderTitle"] as const;
export type Target = (typeof targetNames)[number];

export const modes = [
  { key: "v", label: "Select", icon: MousePointerClick },
  { key: "r", label: "Marquee", icon: Square },
  { key: "d", label: "Draw", icon: Pencil },
  { key: "e", label: "Erase", icon: Eraser },
];
export const properties = {
  fontFamily: "Font",
  fontSize: "Size",
  fontWeight: "Weight",
  lineHeight: "Line height",
  color: "Text color",
  backgroundColor: "Background",
  opacity: "Opacity",
  borderRadius: "Radius",
  border: "Border",
  width: "Width",
  height: "Height",
  padding: "Padding",
  margin: "Margin",
  gap: "Gap",
};
export type Style = Partial<Record<keyof typeof properties, string>>;
