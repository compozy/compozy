/**
 * Feed and attention fixtures for the "Release checks" extension.
 * Re-exported from `./fixtures-release-rich.ts`.
 */
import type { PermissionRequest } from "@/systems/session/types";

import { CHECKOUT_AFTER_SVG } from "./catalog-assets";
import type { CatalogAttentionEntry, CatalogFeedItem } from "./catalog-types";
import { releaseIsoAgo } from "./fixtures-release-shell";

const LONG_SYMBOLICATION_REPORT = [
  "Completed binary size and crash symbolication audit for build `418` across iOS (`arm64`) and Android (`arm64-v8a`, `armeabi-v7a`).",
  "",
  "### Size delta against v2.3.4",
  "- Core binary grew `+340 KB` due to offline queue persistence and WebP encoder tables.",
  "- Removed legacy Lottie JSON bundles (`-910 KB`), keeping net IPA size at `42.8 MB`.",
  "- Play Store split APKs dropped `-420 KB` on `arm64-v8a` devices.",
  "",
  "### Symbolication check",
  "Verified 100% of frames in the last 14 TestFlight stack traces resolve to exact source lines:",
  "1. `CheckoutSheetController.swift:148` (Apple Pay sheet dismissal race fixed in commit `a7b31c0`).",
  "2. `OfflineSyncEngine.kt:294` (Retry backoff jitter verified under airplane mode).",
  "3. `PushTokenRegistrar.swift:82` (APNs sandbox/production entitlement verified).",
  "4. `ReceiptValidator.kt:119` (Play Billing v7 acknowledgment timeout increased to 15s).",
  "",
  "### Remaining action items",
  "- Confirm Japanese and German screenshot sets match the updated checkout headline spacing.",
  "- Renew distribution provisioning profile `com.acme.mobile.appstore` within 4 hours.",
  "- Keep phased rollout capped at 10% for the first 24 hours while monitoring Android 14 cold start.",
].join("\n");

export const RELEASE_EARLIER_FEED_ITEMS: readonly CatalogFeedItem[] = [
  {
    key: "evt-8",
    number: 8,
    author: "ci-runner",
    kind: "system",
    time: releaseIsoAgo(25 * 60),
    spans: [
      { kind: "text", value: "Release checklist initialized for tag v2.4.0-rc2 (build 418)." },
    ],
    media: [],
  },
  {
    key: "evt-9",
    number: 9,
    author: "ios-build",
    kind: "done",
    time: releaseIsoAgo(24 * 60 + 20),
    spans: [
      { kind: "text", value: "Signed universal archive " },
      { kind: "code", value: "AcmeMobile-2.4.0-418.ipa" },
      { kind: "text", value: " (42.8 MB) and uploaded to TestFlight." },
    ],
    media: [],
  },
  {
    key: "evt-10",
    number: 10,
    author: "android-build",
    kind: "done",
    time: releaseIsoAgo(23 * 60 + 40),
    spans: [
      {
        kind: "text",
        value: "Uploaded signed AAB to Play Console internal track with zero Lint errors.",
      },
    ],
    media: [],
  },
  {
    key: "evt-11",
    number: 11,
    author: "store-qa",
    kind: "note",
    time: releaseIsoAgo(23 * 60),
    spans: [{ kind: "text", value: "Starting visual regression pass across 10 store locales." }],
    media: [],
  },
];

/**
 * Spans Yesterday (#12) and Today (#13..#15) inside the 90-minute run window so the Today
 * day divider, Error tag with normal body text (#13), unread divider (2 unread from #14),
 * highlighted cited entry (#14), and clamped long report with "Show more" (#15) all land
 * cleanly inside the first viewport at 1396 by 693 with no manual scroll.
 */
export const RELEASE_FEED_ITEMS: readonly CatalogFeedItem[] = [
  {
    key: "evt-12",
    number: 12,
    author: "store-qa",
    kind: "done",
    time: releaseIsoAgo(22 * 60),
    spans: [{ kind: "text", value: "Archived v2.4.0-rc1 checkout sheet baseline capture." }],
    media: [
      {
        id: "cap-feed-1",
        asset: CHECKOUT_AFTER_SVG,
        caption: "Checkout sheet v2.4",
        width: 1200,
        height: 750,
      },
    ],
  },
  {
    key: "evt-13",
    number: 13,
    author: "android-build",
    kind: "error",
    time: releaseIsoAgo(27),
    spans: [
      { kind: "text", value: "Android 14 beta crash-free rate dipped to 99.1% in " },
      { kind: "code", value: "OfflineSyncEngine.kt:294" },
      { kind: "text", value: "." },
    ],
    media: [],
  },
  {
    key: "evt-14",
    number: 14,
    author: "release-audit",
    kind: "done",
    time: releaseIsoAgo(14),
    spans: [
      { kind: "text", value: "Profile " },
      { kind: "code", value: "com.acme.mobile.appstore" },
      { kind: "text", value: " expires in 4h; renew before submit." },
    ],
    media: [],
  },
  {
    key: "evt-15",
    number: 15,
    author: "symbol-audit",
    kind: "note",
    time: releaseIsoAgo(4),
    replyTo: 14,
    spans: [],
    markdown: LONG_SYMBOLICATION_REPORT,
    media: [],
  },
];

const FASTLANE_APPROVAL_REQUEST: PermissionRequest = {
  requestId: "perm-rel-fastlane-418",
  toolId: "compozy__terminal_exec",
  toolName: "compozy__terminal_exec",
  toolInput: {
    command: "fastlane",
    args: ["pilot", "upload", "--ipa", "build/AcmeMobile-418.ipa", "--skip_waiting"],
    cwd: "~/Dev/mobile-app",
    risk: "ordinary",
  },
  action: "execute",
  resource: "",
};

export const RELEASE_ATTENTION_ITEMS: readonly CatalogAttentionEntry[] = [
  {
    id: "rel-attn-question",
    kind: "question",
    sessionId: "sess-and-notes",
    sourceName: "android-build",
    title: "Android 14 cold-start crash rate (99.1%)",
    detail: "Target floor is 99.5%. Six crashes came from OfflineSyncEngine warm cache migration.",
    since: releaseIsoAgo(9),
    status: "failed",
    answerText: "Hold Android at 10% phased rollout",
    errorCause: "Couldn't send answer: release runner timed out after 10s.",
    allowOwnWords: true,
    choices: [
      {
        id: "opt-phased",
        title: "Hold Android at 10% phased rollout",
        summary: "Unblocks iOS 2.4.0 today; patch lands in 2.4.1.",
        recommended: true,
      },
      {
        id: "opt-block",
        title: "Block both platforms for build 419",
        summary: "Keeps versions aligned; adds ~2 hours.",
      },
      {
        id: "opt-ship",
        title: "Override floor and ship to 100%",
        summary: "Records release owner sign-off in audit log.",
      },
    ],
  },
  {
    id: "rel-attn-approval",
    kind: "approval",
    sessionId: "sess-ios-418",
    sourceName: "ios-build",
    since: releaseIsoAgo(5),
    status: "open",
    permission: FASTLANE_APPROVAL_REQUEST,
    subject: null,
  },
  {
    id: "rel-attn-program",
    kind: "program",
    title: "Store screenshot checksum mismatch on ja-JP",
    text: "Rendered headline wrapped onto three lines in the 6.7-inch Japanese frame. Re-capture after copy trim or skip this locale for rc2.",
    since: releaseIsoAgo(2),
    status: "open",
    actions: [
      {
        id: "act-skip-locale",
        label: "Skip locale",
        tool: "ext__release_checks__skip_locale",
        input: { locale: "ja-JP" },
        tone: "default",
      },
      {
        id: "act-recapture-locale",
        label: "Re-capture ja-JP",
        tool: "ext__release_checks__recapture",
        input: { locale: "ja-JP", build: 418 },
        tone: "primary",
      },
    ],
  },
];
