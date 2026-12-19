export interface BrowserDesktopBridge {
  authorize: (tab: string) => Promise<{ src: string; partition: string }>;
  toggleDevTools: (tab: string) => Promise<void>;
  pick: (tab: string, session: string | null) => Promise<void>;
  on: (
    event: "popup" | "crash" | "turn" | "pointer" | "pick" | "devtools",
    handler: (data: Record<string, unknown>) => void
  ) => () => void;
}
export function browserDesktopBridge() {
  return (window as Window & { compozyDesktop?: { browser?: BrowserDesktopBridge } }).compozyDesktop
    ?.browser;
}

export function subscribeToBrowser(
  bridge: BrowserDesktopBridge,
  id: string,
  name: Parameters<BrowserDesktopBridge["on"]>[0],
  callback: (data: Record<string, unknown>) => void
) {
  return bridge.on(name, data => {
    if (data.tab_id === id) callback(data);
  });
}
