/** Browser answers of the daemon, for the tests of the session surfaces that read them. */
import type { OperationResponse } from "@/lib/api-contract";
import type { BrowserTab } from "@/systems/browser";

export function browserTabFixture(tab: Partial<BrowserTab> = {}): BrowserTab {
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
    control: { annotating: false, devtools: false, draining: false, epoch: 1, owner: "human" },
    pending_dialog: null,
    pending_file_choosers: [],
    runtime: "headless",
    vault_tainted: false,
    viewport: { mode: "fill", width: 800, height: 600 },
    ...tab,
  };
}

export function browserTabPageFixture(
  tabs: BrowserTab[] = []
): OperationResponse<"browserList", 200> {
  return {
    tabs,
    next_cursor: "",
    total: tabs.length,
    awake: tabs.length,
    audible: 0,
    agents_active: 0,
    pending_logins: 0,
    catalog: { epoch: "test", seq: 0 },
  };
}
