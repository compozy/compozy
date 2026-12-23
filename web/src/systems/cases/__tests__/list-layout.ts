/** jsdom has no layout: the list viewport gets a height and each row measures at its estimate. */
const VIEWPORT_PX = 600;
const ROW_PX = 58;

const restorers: Array<() => void> = [];
const scrollTops = new WeakMap<Element, number>();

function patch(target: object, key: string, descriptor: PropertyDescriptor) {
  const original = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { configurable: true, ...descriptor });
  restorers.push(() => {
    if (original) Object.defineProperty(target, key, original);
    else delete (target as Record<string, unknown>)[key];
  });
}

const isViewport = (element: Element) => element.getAttribute("data-slot") === "virtual-list";

export function installListLayout() {
  const size = (fallback: number) =>
    function (this: HTMLElement) {
      if (isViewport(this)) return VIEWPORT_PX;
      return this.hasAttribute("data-index") ? ROW_PX : fallback;
    };
  patch(HTMLElement.prototype, "offsetHeight", { get: size(0) });
  patch(HTMLElement.prototype, "offsetWidth", { get: size(0) });
  patch(Element.prototype, "clientHeight", {
    get(this: Element) {
      return isViewport(this) ? VIEWPORT_PX : 0;
    },
  });
  patch(Element.prototype, "scrollTop", {
    get(this: Element) {
      return scrollTops.get(this) ?? 0;
    },
    set(this: Element, value: number) {
      scrollTops.set(this, value);
    },
  });
  patch(Element.prototype, "scrollTo", {
    value(this: Element, options?: ScrollToOptions) {
      if (typeof options?.top === "number") scrollTops.set(this, options.top);
    },
  });
}

export function removeListLayout() {
  for (const restore of restorers.splice(0).reverse()) restore();
}
