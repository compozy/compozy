/** What each member reads, searches, changes and runs. The turns of the fixtures draw from it. */
export interface ToolTopic {
  read: readonly string[];
  search: readonly string[];
  edit: readonly string[];
  run: readonly string[];
  web?: readonly string[];
}

const LEAD: ToolTopic = {
  read: ["_plan.md", "the report of ref-t3-native", "the report of review-fable", "_spec.md"],
  search: ["open tasks", "messages without a reply"],
  edit: ["_plan.md", "_progress.md"],
  run: ["git log --oneline -20", "git worktree list"],
};

const RESEARCH: ToolTopic = {
  read: ["browser-panel.tsx", "session-bridge.ts", "view-host.swift", "frame-encoder.rs"],
  search: ["pointer events", "resize observer", "device pixel ratio", "frame queue"],
  edit: ["report.md"],
  run: ["git log -- browser", "node measure-frames.mjs"],
  web: ["developer.mozilla.org", "chromedevtools.github.io"],
};

const BUILD: ToolTopic = {
  read: ["stream.go", "live-view.tsx", "browser.contract.ts", "use-frame.ts", "_plan.md"],
  search: ["resize message", "device density", "frame queue", "old frame"],
  edit: ["stream.go", "live-view.tsx", "use-frame.ts", "live-view.test.tsx"],
  run: ["bun run test live-view", "go test ./internal/browser", "bun run lint", "git diff --stat"],
};

const REVIEW: ToolTopic = {
  read: ["stream.go", "live-view.tsx", "_plan.md", "use-frame.ts"],
  search: ["error paths", "missing cleanup", "unused message"],
  edit: ["review.md"],
  run: ["git diff main...browser/live-view", "bun run test live-view"],
};

const CHECK: ToolTopic = {
  read: ["checklist.md"],
  search: ["failed steps"],
  edit: ["checklist.md"],
  run: ["screenshot start page", "screenshot after resize"],
  web: ["a site with a sign-in form", "a long news page", "a page with a download"],
};

const OWN: Readonly<Record<string, Partial<ToolTopic>>> = {
  "s2-native": {
    read: ["native-view.swift", "window-manager.ts", "browser.contract.ts"],
    search: ["view order", "window moved", "shared profile"],
    edit: ["native-view.swift", "window-manager.ts"],
    run: ["swift build", "bun run test window-manager"],
  },
  "s3-contracts": {
    read: ["stream.go", "native-view.swift", "browser.contract.ts"],
    search: ["message names", "resize message"],
    edit: ["browser.contract.ts", "contract.test.ts"],
    run: ["bun run codegen", "bun run test contract"],
  },
  "s4-media-journal": {
    read: ["downloads.go", "history-page.tsx", "store.go"],
    search: ["download started", "disk full", "filter by day"],
    edit: ["history-page.tsx", "downloads.go", "downloads_test.go"],
    run: ["go test ./internal/downloads", "bun run test history-page"],
  },
  "s5-window": {
    read: ["browser-window.tsx", "use-drag.ts", "browser.contract.ts"],
    search: ["drag end", "resize message"],
    edit: ["browser-window.tsx", "use-drag.ts"],
    run: ["bun run test browser-window", "bun run lint"],
  },
  "s6-home": {
    read: ["start-page.tsx", "saved-tabs.ts"],
    search: ["saved tabs", "last session"],
    edit: ["start-page.tsx", "saved-tabs.ts"],
    run: ["bun run test start-page", "bun run lint"],
  },
};

const BY_GROUP: Readonly<Record<string, ToolTopic>> = {
  lead: LEAD,
  research: RESEARCH,
  build: BUILD,
  review: REVIEW,
  check: CHECK,
};

export function topicOf(name: string, groupId: string): ToolTopic {
  const base = BY_GROUP[groupId] ?? BUILD;
  return { ...base, ...OWN[name] };
}
