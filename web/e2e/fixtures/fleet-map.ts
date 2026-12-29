import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";

import { agentInstanceFixture } from "@/systems/agent/mocks/instance-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { catalogPage, linkedComputer, serveLinkedComputers } from "./linked-computers";
import type { BrowserRuntime } from "./runtime";

export const MAP_STYLES = ["offices", "city", "islands"] as const;
export type MapStyle = (typeof MAP_STYLES)[number];

const HERE = "cmp_e2e_here";
const STUDIO = "cmp_e2e_studio";
const MINUTE_MS = 60_000;

/**
 * Two computers on a normal day: a family that works here, a session that asks a question, and on
 * the Mac Studio an always-on agent, a child of the family and a message from its leader.
 */
export async function serveTwoComputers(
  page: Page,
  runtime: BrowserRuntime,
  lead: SessionPayload
): Promise<void> {
  const startedAt = new Date(Date.now() - 12 * MINUTE_MS).toISOString();
  const working = (
    id: string,
    name: string,
    provider: string,
    overrides: Partial<SessionPayload> = {}
  ): SessionPayload => ({
    ...lead,
    id,
    name,
    badge: "running",
    board_column: "working",
    lineage: null,
    pending_interactions: [],
    runtime: { ...lead.runtime, effective: { ...lead.runtime.effective, provider } },
    created_at: startedAt,
    updated_at: startedAt,
    ...overrides,
  });
  const here = [
    working(lead.id, "Ship the new checkout", "claude"),
    working("sess-e2e-tests", "Write the payment tests", "codex", {
      tree_parent_session_id: lead.id,
    }),
    working("sess-e2e-page", "Update the checkout page", "claude", {
      tree_parent_session_id: lead.id,
    }),
    working("sess-e2e-login", "Fix the sign-in error", "gemini", {
      badge: "waiting-for-input",
      board_column: "needs_you",
      pending_interactions: [
        {
          interaction_id: "int-e2e-login",
          provider_request_id: "request-e2e-login",
          session_id: "sess-e2e-login",
          kind: "clarify",
          status: "pending",
          title: "Keep the old session cookie?",
          choices: ["Keep it", "Remove it"],
          choices_only: true,
          created_at: startedAt,
        },
      ],
    }),
  ];
  const review = working("sess-e2e-review", "Review the pull request", "codex");
  const onStudio = [
    review,
    working("sess-e2e-mac", "Test the desktop app", "claude", {
      started_by: { kind: "computer", computer_id: HERE, session_id: lead.id },
    }),
    working("sess-e2e-build", "Prepare the build", "gemini"),
  ];
  await serveLinkedComputers(
    page,
    runtime,
    [
      {
        computer: linkedComputer({
          id: STUDIO,
          name: "studio",
          device_kind: "mac-studio",
          model: "Mac Studio",
        }),
        sessions: onStudio,
        // A clock that is ahead. The line then stays while the test takes its pictures.
        messages: () => [
          {
            id: "rcpt_e2e_review",
            kind: "message",
            created_at: new Date(Date.now() + 10 * MINUTE_MS).toISOString(),
            from: { kind: "computer", computer_id: HERE, session_id: lead.id },
            to: { session_id: review.id, workspace_id: review.workspace_id ?? "" },
          },
        ],
        agents: [
          agentInstanceFixture({
            id: "ainst-e2e-lookout",
            agent_name: "lookout",
            label: "Lookout",
            workspace_id: lead.workspace_id ?? "",
            activity: "working",
            main_session_id: "sess-e2e-lookout",
            next_wake_at: new Date(Date.now() + 25 * MINUTE_MS).toISOString(),
            resolved_appearance: {
              version: 1,
              avatar: "character",
              character: "animals/owl",
              body: { id: "outfits/wizard" },
            },
          }),
        ],
      },
    ],
    {
      id: HERE,
      name: "macbook",
      platform: "darwin_arm64",
      device_kind: "macbook",
      model: "MacBook Pro",
    }
  );
  await page.route(
    url => url.pathname === "/api/sessions",
    route => {
      const request = route.request();
      if (request.method() !== "GET") return route.fallback();
      return route.fulfill({ json: catalogPage(new URL(request.url()).searchParams, here) });
    }
  );
}

/** The map with the art of this style on the screen. */
export async function mapInStyle(page: Page, style: MapStyle): Promise<Locator> {
  const map = page.locator(`.fv-stage[data-fv-style="${style}"]:visible`);
  await expect(map).toHaveAttribute("aria-busy", "false", { timeout: 30_000 });
  return map;
}

export async function pickMapStyle(page: Page, style: MapStyle): Promise<Locator> {
  await page.getByTestId("fleet-style-picker").click();
  await page.getByTestId(`fleet-style-${style}`).click();
  return mapInStyle(page, style);
}

export async function chooseTheme(
  page: Page,
  runtime: BrowserRuntime,
  theme: "dark" | "light"
): Promise<void> {
  await page.goto(runtime.url("/settings/appearance"), { waitUntil: "domcontentloaded" });
  await page.getByTestId(`os-appearance-theme-${theme}`).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
}

/** Attaches a picture to the report. CI publishes each `fleet-*.png` in `fleet-ui-shard-<n>`. */
export async function attachPicture(
  target: Page | Locator,
  testInfo: TestInfo,
  name: string
): Promise<void> {
  const path = testInfo.outputPath(`fleet-${name}.png`);
  await target.screenshot({ animations: "disabled", path });
  await testInfo.attach(`fleet-${name}`, { path, contentType: "image/png" });
}
