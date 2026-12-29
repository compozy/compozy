import type { OperationResponse } from "@/lib/api-contract";
import type { BrowserStatus, BrowserTab } from "../types";

/** A headless tab of the project home that no agent uses. */
export function browserTabFixture(overrides: Partial<BrowserTab> = {}): BrowserTab {
  return {
    tab_id: "brw_test",
    title: "Preview",
    url: "http://localhost:5173",
    browser_profile: "default",
    home_session_id: "",
    group: { key: "operator", label: "", color: 0, order: 0 },
    position: 0,
    pinned: false,
    life: 1,
    use: {},
    audible: false,
    muted: false,
    control: {
      owner: "unclaimed",
      epoch: 1,
      annotating: false,
      devtools: false,
      draining: false,
    },
    pending_dialog: null,
    pending_file_choosers: [],
    runtime: "headless",
    vault_tainted: false,
    viewport: { mode: "fill", width: 800, height: 600 },
    ...overrides,
  };
}

type BrowserTabPage = OperationResponse<"browserList", 200>;

/** One page of the tab list. The counts agree with the tabs that it contains. */
export function browserTabPageFixture(
  tabs: BrowserTab[] = [],
  overrides: Partial<Omit<BrowserTabPage, "tabs">> = {}
): BrowserTabPage {
  return {
    tabs,
    window_close: true,
    next_cursor: "",
    total: tabs.length,
    awake: tabs.filter(tab => tab.state !== "dormant").length,
    audible: tabs.filter(tab => tab.audible).length,
    agents_active: 0,
    pending_logins: 0,
    catalog: { epoch: "test", seq: 0 },
    ...overrides,
  };
}

/** The status of an installed engine that has no open tab. */
export function browserStatusFixture(overrides: Partial<BrowserStatus> = {}): BrowserStatus {
  return {
    active_tabs: 0,
    awake: 0,
    asleep: 0,
    limit: 24,
    desktop_bridge: false,
    dev_servers: [],
    engine: {
      state: "installed",
      version: "131.0.6778.85",
      executable_path: "/opt/chromium/chrome",
      remediation_command: "",
      bytes_downloaded: 0,
      bytes_total: 0,
    },
    ...overrides,
  };
}
