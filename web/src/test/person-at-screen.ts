import { act } from "@testing-library/react";
import { vi } from "vitest";

const INPUT_EVENTS = new Set(["pointerdown", "keydown", "wheel"]);

/** jsdom marks each dispatched event as untrusted and does not let a test change the mark. */
function asTrusted(event: Event): Event {
  return new Proxy(event, {
    get(target, key) {
      if (key === "isTrusted") return true;
      const value: unknown = Reflect.get(target, key, target);
      return typeof value === "function" ? value.bind(target) : value;
    },
  });
}

/**
 * A person in front of the page: what is on the screen, which application has the focus, and input
 * that the browser trusts. jsdom has no layout, no focused application and no trusted input.
 */
export function personAtScreen() {
  const observed = new Map<Element, Set<IntersectionObserverCallback>>();
  class Observer {
    private readonly callback: IntersectionObserverCallback;
    private readonly nodes = new Set<Element>();
    constructor(callback: IntersectionObserverCallback) {
      this.callback = callback;
    }
    observe(node: Element) {
      this.nodes.add(node);
      observed.set(
        node,
        (observed.get(node) ?? new Set<IntersectionObserverCallback>()).add(this.callback)
      );
    }
    unobserve(node: Element) {
      this.nodes.delete(node);
      observed.get(node)?.delete(this.callback);
    }
    disconnect() {
      for (const node of this.nodes) this.unobserve(node);
    }
  }
  vi.stubGlobal("IntersectionObserver", Observer);

  let focused = true;
  const focus = vi.spyOn(document, "hasFocus").mockImplementation(() => focused);

  const trusted = new WeakSet<Event>();
  const wrapped = new WeakMap<object, EventListener>();
  const add = window.addEventListener.bind(window);
  const remove = window.removeEventListener.bind(window);
  const adding = vi
    .spyOn(window, "addEventListener")
    .mockImplementation((type, listener, options) => {
      if (!INPUT_EVENTS.has(type) || typeof listener !== "function") {
        add(type, listener, options);
        return;
      }
      const wrapper =
        wrapped.get(listener) ??
        ((event: Event) => listener.call(window, trusted.has(event) ? asTrusted(event) : event));
      wrapped.set(listener, wrapper);
      add(type, wrapper, options);
    });
  const removing = vi
    .spyOn(window, "removeEventListener")
    .mockImplementation((type, listener, options) => {
      const wrapper = typeof listener === "function" ? wrapped.get(listener) : undefined;
      remove(type, wrapper && INPUT_EVENTS.has(type) ? wrapper : listener, options);
    });

  const report = (content: Element, ratio: number) =>
    act(() => {
      for (const [node, callbacks] of observed) {
        if (!node.contains(content)) continue;
        const entry = { isIntersecting: ratio > 0, intersectionRatio: ratio, target: node };
        for (const callback of callbacks) {
          callback([entry as IntersectionObserverEntry], {} as IntersectionObserver);
        }
      }
    });

  return {
    /** Puts the observed content on the screen. */
    show: (content: Element) => report(content, 1),
    /** Moves the observed content off the screen. */
    hide: (content: Element) => report(content, 0),
    setApplicationFocus: (value: boolean) => {
      focused = value;
    },
    /** Input of the person. Use `dispatchEvent` for an event that a program makes. */
    input: (target: Element, event: Event) =>
      act(() => {
        trusted.add(event);
        target.dispatchEvent(event);
      }),
    leave: () => {
      adding.mockRestore();
      removing.mockRestore();
      focus.mockRestore();
      vi.unstubAllGlobals();
    },
  };
}
