/**
 * Grouped list and session-bound list fixtures for the "Release checks" extension.
 * Re-exported from `./fixtures-release.ts`.
 */
import type { CatalogListGroup } from "./catalog-types";
import { RELEASE_SNAPSHOT, releaseIsoAgo } from "./fixtures-release-shell";

export const RELEASE_LIST_GROUPS: readonly CatalogListGroup[] = [
  {
    id: "grp-attention",
    title: "Needs attention",
    count: RELEASE_SNAPSHOT.needsOperator,
    collapsed: false,
    rows: [
      {
        id: "chk-ios-review",
        title: "App Store review build 418",
        subtitle: "Provisioning profile expires in 4 hours; renew before submission",
        tags: ["ios", "signing"],
        secondaryState: "Expiring cert",
        defaultDetailOpen: true,
        actions: [
          {
            id: "act-renew-cert",
            label: "Renew profile",
            tool: "ext__release_checks__renew_profile",
            input: { build: 418, platform: "ios" },
            tone: "primary",
          },
          {
            id: "act-inspect-cert",
            label: "Inspect certificate",
            tool: "ext__release_checks__inspect_cert",
            input: { build: 418 },
          },
        ],
        detail: {
          summary:
            "Distribution profile com.acme.mobile.appstore expires in 4 hours. Renewal updates Xcode Cloud signing automatically.",
          fields: [
            { label: "Bundle ID", value: "com.acme.mobile", mono: true },
            { label: "Build", value: "2.4.0 (418)", mono: true },
          ],
        },
        children: [
          {
            id: "chk-ios-entitlements",
            title: "Push notification entitlements",
            subtitle: "Verified aps-environment=production",
            tags: ["ios"],
            actions: [],
          },
          {
            id: "chk-ios-privacy",
            title: "PrivacyInfo.xcprivacy manifest",
            subtitle: "All required reason APIs declared",
            tags: ["compliance"],
            actions: [],
          },
        ],
      },
      {
        id: "chk-android-crash",
        title: "Android 14 beta crash rate",
        subtitle: "99.1% crash-free over last 1,200 sessions (threshold 99.5%)",
        tags: ["android", "stability"],
        actions: [
          {
            id: "act-open-crashes",
            label: "Open crash trace",
            tool: "ext__release_checks__crashes",
            input: { platform: "android", build: 418 },
          },
        ],
      },
    ],
  },
  {
    id: "grp-store-sync",
    title: "Store metadata sync",
    count: 0,
    collapsed: false,
    error: "Couldn't reach App Store Connect metadata endpoint (503).",
    rows: [
      {
        id: "chk-meta-en",
        title: "English (en-US) release notes",
        subtitle: "Verified 312 / 4,000 characters",
        tags: ["store"],
        actions: [],
      },
      {
        id: "chk-meta-age",
        title: "Age rating and export compliance",
        subtitle: "ITSAppUsesNonExemptEncryption = false",
        tags: ["compliance"],
        actions: [],
      },
    ],
  },
  {
    id: "grp-passed",
    title: "Passed checks",
    count: RELEASE_SNAPSHOT.passedChecks,
    collapsed: true,
    rows: [
      {
        id: "chk-pass-1",
        title: "iOS universal archive build 418",
        subtitle: "42.8 MB compressed IPA · Xcode 16.2",
        tags: ["ios", "build"],
        actions: [],
      },
      {
        id: "chk-pass-2",
        title: "Android signed AAB bundle",
        subtitle: "31.4 MB Play App Signing verified",
        tags: ["android", "build"],
        actions: [],
      },
      {
        id: "chk-pass-3",
        title: "Third-party license notice bundle",
        subtitle: "142 dependencies checked · zero GPL conflicts",
        tags: ["legal"],
        actions: [],
      },
    ],
  },
  {
    id: "grp-running",
    title: "Running",
    count: RELEASE_SNAPSHOT.runningChecks,
    collapsed: true,
    rows: [
      {
        id: "chk-screenshots",
        title: "Localized store screenshot diff",
        subtitle: "Comparing 10 locales across 6.7-inch and tablet frames",
        tags: ["store", "visual"],
        actions: [
          {
            id: "act-view-diff",
            label: "View captures",
            tool: "ext__release_checks__captures",
            input: { release_id: "rel-240" },
          },
        ],
        children: [
          {
            id: "chk-shot-ja",
            title: "Japanese (ja-JP) 6.7-inch set",
            subtitle: "4 of 6 screens matched baseline",
            tags: ["ja-JP"],
            actions: [],
          },
          {
            id: "chk-shot-de",
            title: "German (de-DE) 6.7-inch set",
            subtitle: "Checking headline wrap on welcome screen",
            tags: ["de-DE"],
            actions: [],
          },
        ],
      },
      {
        id: "chk-dsym",
        title: "Upload dSYM and ProGuard maps",
        subtitle: "Uploading 48.2 MB symbol archive to crash collector",
        tags: ["symbols"],
        actions: [],
      },
      {
        id: "chk-smoke",
        title: "Checkout and Apple Pay device smoke",
        subtitle: "Running on iPhone 16 Pro and Pixel 9 lab devices",
        tags: ["qa"],
        actions: [],
      },
    ],
  },
];

export const RELEASE_SESSION_BOUND_GROUPS: readonly CatalogListGroup[] = [
  {
    id: "grp-live-sessions",
    title: "Linked verification sessions",
    count: 4,
    collapsed: false,
    rows: [
      {
        id: "srow-live-ios",
        title: "iOS archive and notarization",
        subtitle: "Running fastlane gym and notarizing build 418",
        tags: ["ios"],
        sessionId: "sess-ios-418",
        secondaryState: "Uploading dSYM",
        sessionBinding: {
          kind: "live",
          sessionId: "sess-ios-418",
          glyph: "running",
          stateWord: "Working",
          runtime: "Claude Opus 5.5",
          branch: "release/2.4-ios",
          updatedAt: releaseIsoAgo(0, 14),
        },
        actions: [
          {
            id: "act-open-ios",
            label: "Open session",
            tool: "ext__release_checks__open",
            input: { session_id: "sess-ios-418" },
          },
        ],
      },
      {
        id: "srow-live-notes",
        title: "Android release notes review",
        subtitle: "Waiting on confirmation for staged rollout copy",
        tags: ["android", "copy"],
        sessionId: "sess-and-notes",
        secondaryState: "Draft ready",
        sessionBinding: {
          kind: "live",
          sessionId: "sess-and-notes",
          glyph: "attention",
          stateWord: "Needs your answer",
          runtime: "GPT-6 Astra",
          branch: "release/2.4-notes",
          updatedAt: releaseIsoAgo(3),
        },
        actions: [
          {
            id: "act-open-notes",
            label: "Open session",
            tool: "ext__release_checks__open",
            input: { session_id: "sess-and-notes" },
          },
        ],
      },
      {
        id: "srow-deleted",
        title: "Smoke test run #416",
        subtitle: "Superseded after hotfix commit 9c4d1f2",
        tags: ["qa"],
        sessionId: "sess-smoke-416",
        sessionBinding: {
          kind: "deleted",
          sessionId: "sess-smoke-416",
        },
        actions: [],
      },
      {
        id: "srow-restricted",
        title: "Private security signing check",
        tags: ["security"],
        sessionId: "sess-sec-991",
        sessionBinding: {
          kind: "restricted",
          sessionId: "sess-sec-991",
        },
        actions: [],
      },
    ],
  },
  {
    id: "grp-queued-sessions",
    title: "Queued device lab runs",
    count: 2,
    collapsed: false,
    loading: true,
    rows: [],
  },
];
