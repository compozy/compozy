import { Image } from "expo-image";

import mark from "../../../assets/mark.png";

/** The Compozy symbol. Decorative: the text on the screen names the product. */
export function BrandMark({
  size,
  onShown,
}: {
  size: number;
  /** The symbol is on the screen, or it cannot load. */
  onShown?(): void;
}) {
  return (
    <Image
      source={mark}
      style={{ width: size, height: size }}
      accessibilityIgnoresInvertColors
      accessibilityElementsHidden
      importantForAccessibility="no"
      onDisplay={onShown}
      onError={onShown}
    />
  );
}
