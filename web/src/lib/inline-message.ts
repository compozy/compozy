import { createElement, Fragment, type ReactNode } from "react";

const SLOT = "\uFFFC";

/**
 * Keeps each element in the position that the translated sentence gives to its input:
 * `inlineMessage(name => m.greeting({ name }, { locale }), <b>{name}</b>)`.
 * The message gets one marker per element, in the order of the elements.
 */
export function inlineMessage(
  message: (...slots: string[]) => string,
  ...elements: ReactNode[]
): ReactNode {
  const text = message(...elements.map((_, index) => `${SLOT}${index}`));
  // The capture group puts the number of an element at each odd position.
  const parts = text
    .split(/\uFFFC(\d)/)
    .map((part, index) => (index % 2 === 0 ? part : elements[Number(part)]));
  return createElement(Fragment, null, ...parts);
}
