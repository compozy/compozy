import { messageCatalogs } from "../packages/i18n/scripts/vite";
import babel from "@rolldown/plugin-babel";
import tailwindcss from "@tailwindcss/vite";
import viteReact, { reactCompilerPreset } from "@vitejs/plugin-react";
import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vitest/config";

const sharedExclude = ["**/node_modules/**", "**/dist/**", "tests/visual/*.spec.ts"];

// `.test.ts` suites that use jsdom, DOM/browser globals, RTL hooks, or modules that load
// browser-only workers (`@pierre/diffs/worker/worker.js?worker`, which test-setup replaces).
// Every other `.test.ts` and `.spec.ts` suite runs in the lightweight `web-node` project without
// jsdom or test-setup.
const webDomTsTests = [
  "e2e/fixtures/__tests__/browser-artifact-session.test.ts",
  "src/components/assistant-ui/__tests__/session-mention-model.test.ts",
  "src/components/assistant-ui/__tests__/session-speech-markdown.test.ts",
  "src/components/assistant-ui/__tests__/session-timeline.logic.test.ts",
  "src/components/assistant-ui/__tests__/timeline-scroll-anchoring.test.ts",
  "src/hooks/__tests__/debounced-input-store.test.ts",
  "src/hooks/routes/__tests__/loop-bindings-map.test.ts",
  "src/hooks/routes/__tests__/session-page-controls-store.test.ts",
  "src/lib/__tests__/edge-fade.test.ts",
  "src/lib/__tests__/hosted-browser-auth.test.ts",
  "src/lib/__tests__/scroll-owner.test.ts",
  "src/lib/__tests__/ticketed-event-source.test.ts",
  "src/lib/__tests__/ticketed-web-socket.test.ts",
  "src/routes/_app/__tests__/-automations.test.ts",
  "src/routes/_app/__tests__/-session-workspace-switch-action.test.ts",
  "src/storybook/__tests__/msw.test.ts",
  "src/storybook/__tests__/route-story-registry.test.ts",
  "src/systems/agent/lib/__tests__/agent-detail-settings-search.test.ts",
  "src/systems/automation/hooks/__tests__/use-automation-time-zone.test.ts",
  "src/systems/automation/lib/__tests__/automation-form-schedule.test.ts",
  "src/systems/automation/lib/__tests__/automation-formatters.test.ts",
  "src/systems/automation/lib/__tests__/automation-list-filters.test.ts",
  "src/systems/automation/lib/__tests__/automation-run-model.test.ts",
  "src/systems/automation/lib/__tests__/automation-sentence.test.ts",
  "src/systems/automation/lib/__tests__/query-keys.test.ts",
  "src/systems/automation/lib/__tests__/query-options.test.ts",
  "src/systems/browser/lib/__tests__/desktop-guest-layer.test.ts",
  "src/systems/dashboard/__tests__/home-scope.test.ts",
  "src/systems/browser/lib/__tests__/browser-wire-client.test.ts",
  "src/systems/extensions/hooks/__tests__/use-extension-detail-state.test.ts",
  "src/systems/fleet/lib/__tests__/build-snapshot.test.ts",
  "src/systems/loops/adapters/__tests__/loops-api.test.ts",
  "src/systems/loops/lib/__tests__/query-keys.test.ts",
  "src/systems/loops/lib/__tests__/query-options.test.ts",
  "src/systems/marketplace/components/__tests__/marketplace-ui.test.ts",
  "src/systems/model-catalog/hooks/__tests__/use-refresh-all-models.test.ts",
  "src/systems/model-catalog/hooks/__tests__/use-runtime-model-catalog.test.ts",
  "src/systems/onboarding/stores/__tests__/use-onboarding-draft-store.test.ts",
  "src/systems/os/apps/agents/__tests__/agent-window-location.test.ts",
  "src/systems/os/apps/loops/__tests__/loop-window-location.test.ts",
  "src/systems/os/apps/loops/__tests__/loops-catalog-model.test.ts",
  "src/systems/os/apps/loops/__tests__/use-loop-quarantine-recovery.test.ts",
  "src/systems/os/apps/loops/__tests__/use-loop-run-page-state.test.ts",
  "src/systems/os/apps/marketplace/__tests__/marketplace-window-location.test.ts",
  "src/systems/os/apps/terminal/__tests__/use-terminal-window-controller-state.test.ts",
  "src/systems/os/components/__tests__/os-command-palette-focus.test.ts",
  "src/systems/os/hooks/__tests__/use-attention-notifier.test.ts",
  "src/systems/os/hooks/__tests__/window-manager-runtime.test.ts",
  "src/systems/os/lib/__tests__/app-registry.test.ts",
  "src/systems/os/lib/__tests__/attention-delivery.test.ts",
  "src/systems/os/lib/__tests__/attention-model.test.ts",
  "src/systems/os/lib/__tests__/cmd-palette-client-ops.test.ts",
  "src/systems/os/lib/__tests__/cmd-palette-dispatch.test.ts",
  "src/systems/os/lib/__tests__/cmd-palette-registry.test.ts",
  "src/systems/os/lib/__tests__/layout-gesture-cancellation.test.ts",
  "src/systems/os/lib/__tests__/os-palette-domain-search.test.ts",
  "src/systems/os/lib/__tests__/palette-session-filters.test.ts",
  "src/systems/os/lib/__tests__/router-entry-bridge.test.ts",
  "src/systems/os/lib/__tests__/routing-coordinator.test.ts",
  "src/systems/os/lib/__tests__/shortcut-eligibility.test.ts",
  "src/systems/os/lib/__tests__/system-notification-channel.test.ts",
  "src/systems/os/lib/__tests__/window-manager-client-identity.test.ts",
  "src/systems/os/lib/__tests__/window-manager-query.test.ts",
  "src/systems/os/lib/__tests__/window-manager-shortcuts.test.ts",
  "src/systems/os/lib/__tests__/workspace-switch-barrier.test.ts",
  "src/systems/profiles/lib/__tests__/profile-identity.test.ts",
  "src/systems/profiles/stores/__tests__/profile-view-store.test.ts",
  "src/systems/session/adapters/__tests__/session-api-approve.test.ts",
  "src/systems/session/adapters/__tests__/session-api.test.ts",
  "src/systems/session/hooks/__tests__/session-permission-decision-store.test.ts",
  "src/systems/session/hooks/__tests__/use-audio-level.test.ts",
  "src/systems/session/hooks/__tests__/use-dictation-clock.test.ts",
  "src/systems/session/hooks/__tests__/use-session-commands.test.ts",
  "src/systems/session/hooks/__tests__/use-session-derive.test.ts",
  "src/systems/session/hooks/__tests__/use-session-selection.test.ts",
  "src/systems/session/hooks/__tests__/use-session-sidebar-state.test.ts",
  "src/systems/session/lib/__tests__/always-on-scope.test.ts",
  "src/systems/session/lib/__tests__/file-path-links.test.ts",
  "src/systems/session/lib/__tests__/query-options.test.ts",
  "src/systems/session/lib/__tests__/session-badge.test.ts",
  "src/systems/session/lib/__tests__/session-board-card.test.ts",
  "src/systems/session/lib/__tests__/session-board-label-query.test.ts",
  "src/systems/session/lib/__tests__/session-catalog-auto-fill.test.ts",
  "src/systems/session/lib/__tests__/session-folders.test.ts",
  "src/systems/session/lib/__tests__/session-labeled-catalog-gate.test.ts",
  "src/systems/session/lib/__tests__/session-list-filter.test.ts",
  "src/systems/session/lib/__tests__/session-list-stops.test.ts",
  "src/systems/session/lib/__tests__/session-list-together-label-sections.test.ts",
  "src/systems/session/lib/__tests__/session-list-together.test.ts",
  "src/systems/session/lib/__tests__/session-reparent.test.ts",
  "src/systems/session/lib/__tests__/session-smooth-reveal.test.ts",
  "src/systems/session/lib/__tests__/session-tree.test.ts",
  "src/systems/session/lib/__tests__/session-unlabeled-catalog-denial.test.ts",
  "src/systems/session/lib/__tests__/voice-microphone.test.ts",
  "src/systems/session/stores/__tests__/session-prompt-runtime-store.test.ts",
  "src/systems/session/stores/__tests__/session-store.test.ts",
  "src/systems/settings/adapters/__tests__/window-manager-layouts-api.test.ts",
  "src/systems/settings/adapters/__tests__/window-manager-settings-api.test.ts",
  "src/systems/settings/lib/__tests__/window-manager-layout-query.test.ts",
  "src/systems/status/hooks/__tests__/use-daemon-health.test.ts",
  "src/systems/terminal/adapters/__tests__/terminal-socket.test.ts",
  "src/systems/theme/__tests__/theme-runtime.test.ts",
  "src/systems/workspace/stores/__tests__/active-workspace-store.test.ts",
];

export default defineConfig({
  plugins: [
    messageCatalogs(),
    viteReact(),
    // The sign-in test switches languages on the same button and retains consent.
    // The session list test counts the rows that a catalog refresh renders. The thread navigation
    // test counts the settled turns that a streamed token renders, and the Markdown test the path
    // links. The compiler keeps the wiring of these modules, as it does in the app.
    // Vitest uses the server environment. The Vite preset wrapper only runs on clients.
    babel({
      include: [
        /[/\\]account[/\\]components[/\\]sign-in-(?:screen|provider-buttons)\.tsx(?:$|\?)/,
        /[/\\]session-list[/\\]session-list(?:-sections|-thread-list)?\.tsx(?:$|\?)/,
        /[/\\]session[/\\]hooks[/\\]use-(?:session-list-dnd|open-in-editor)\.ts(?:$|\?)/,
        /[/\\]assistant-ui[/\\]hooks[/\\]use-(?:session-navigation-host|subagent-navigation-reveal)\.ts(?:$|\?)/,
      ],
      presets: [reactCompilerPreset().preset],
    }),
    tailwindcss(),
  ],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  test: {
    globals: true,
    pool: "threads",
    // Bounded pool: turbo runs workspace test tasks concurrently (L-030), and
    // 4 jsdom workers exhaust the 16GB CI runners (three OOM'd jobs on PR #520).
    maxWorkers: "50%",
    // Several UI integration suites legitimately exceed Vitest's default timeout
    // under full-suite load; use an explicit budget for stable CI/local verification.
    testTimeout: 20_000,
    exclude: sharedExclude,
    projects: [
      {
        extends: true,
        test: {
          name: "web-node",
          environment: "node",
          include: ["src/**/*.{test,spec}.ts", "e2e/**/*.test.ts", "tests/**/*.test.ts"],
          exclude: [...sharedExclude, ...webDomTsTests],
        },
      },
      {
        extends: true,
        test: {
          name: "web",
          environment: "jsdom",
          setupFiles: ["./src/test-setup.ts"],
          include: ["src/**/*.{test,spec}.tsx", "tests/**/*.test.tsx", ...webDomTsTests],
          exclude: sharedExclude,
        },
      },
    ],
  },
});
