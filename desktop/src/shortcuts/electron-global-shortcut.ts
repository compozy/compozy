import type { ProductWindow } from "../window/product-window";
import { detectAccessibility } from "./accessibility";
import { GlobalShortcutPolicy, type GlobalShortcutLike } from "./global-shortcut-policy";

export class ElectronGlobalShortcut implements GlobalShortcutLike {
  readonly #delegate: GlobalShortcutLike;
  readonly #callbacks = new Map<string, () => void>();

  constructor(delegate: GlobalShortcutLike) {
    this.#delegate = delegate;
  }

  register(accelerator: string, callback: () => void): boolean {
    const registered = this.#delegate.register(accelerator, callback);
    if (registered) this.#callbacks.set(accelerator, callback);
    return registered;
  }

  unregister(accelerator: string): void {
    this.#delegate.unregister(accelerator);
    this.#callbacks.delete(accelerator);
  }

  unregisterAll(): void {
    this.#delegate.unregisterAll();
    this.#callbacks.clear();
  }

  invokeForE2E(accelerator: string): boolean {
    const callback = this.#callbacks.get(accelerator);
    if (callback === undefined) return false;
    callback();
    return true;
  }
}

export function desktopShortcuts(
  globalShortcut: GlobalShortcutLike,
  systemPreferences: Pick<Electron.SystemPreferences, "isTrustedAccessibilityClient">,
  product: () => Pick<ProductWindow, "focus" | "send"> | null,
  wayland: boolean,
  e2e: boolean
) {
  const shortcutRuntime = new ElectronGlobalShortcut(globalShortcut);
  const shortcutPolicy = new GlobalShortcutPolicy({
    globalShortcut: shortcutRuntime,
    wayland,
    accessibility: () =>
      e2e
        ? { allowed: true }
        : detectAccessibility({
            platform: process.platform,
            isTrusted: () => systemPreferences.isTrustedAccessibilityClient(false),
          }),
    onInvoke: commandID => {
      product()?.focus();
      product()?.send("shell:summon", { command_id: commandID });
    },
  });
  if (e2e) {
    Reflect.set(globalThis, "__compozyGlobalShortcutInvoke", (accelerator: string) =>
      shortcutRuntime.invokeForE2E(accelerator)
    );
  }

  return shortcutPolicy;
}
