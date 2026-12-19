interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export function resolveHostedWebviewStyle(rect: Rect, active: boolean, capturing: boolean) {
  const offscreen = capturing ? 0 : -100000;
  return {
    position: "fixed",
    left: active ? rect.x : offscreen,
    top: active ? rect.y : offscreen,
    width: rect.width,
    height: rect.height,
    zIndex: active ? 0 : -1,
    opacity: active ? 1 : capturing ? 0.01 : 0,
    pointerEvents: active ? "auto" : "none",
  } as const;
}

export function webviewCrashRecovery() {
  const crashes: number[] = [];
  return (now: number) => {
    while (crashes.length && now - crashes[0]! >= 30_000) crashes.shift();
    if (crashes.length >= 3) return { exhausted: true, delay: 0 };
    const delay = 250 * 2 ** crashes.length;
    crashes.push(now);
    return { exhausted: false, delay };
  };
}

// Keep hidden capture guests in the compositor without exposing them to input.
export function nudgeCompositor(element: HTMLElement): void {
  element.animate([{ transform: "translateZ(0)" }, { transform: "translateZ(0.01px)" }], {
    duration: 32,
    direction: "alternate",
    iterations: 2,
  });
}
