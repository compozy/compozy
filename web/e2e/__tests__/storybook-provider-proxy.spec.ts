// Suite: Provider proxy settings browser contracts (Web Storybook dev server)
// Invariant: the Provider proxy group states each condition of the proxy, warns about cleartext in
// its form, and fits 320 px and 2560 px with the routed cards, their detail, the session account row
// and the session notice of a quota wait in each language and theme, with a capture of each for the
// review.
// Boundary IN: Web Storybook dev server, preview iframe, MSW, and real Chromium layout.
// Boundary OUT: the connection itself and its daemon state, owned by `settings.spec.ts`; the quota
// wait of a real session, owned by `session-hardening.spec.ts`.
import { expect, test, type Locator } from "@playwright/test";

import { waitForStoryModule } from "../fixtures/storybook-server";
import { openStoryStage, serveWebStorybook, STORY_VIEWS } from "../fixtures/storybook-stage";

const STORYBOOK_PORT = 6107;

const PROXY_STORY_MODULE_PATH =
  "/src/systems/settings/components/stories/provider-proxy-group.stories.tsx";
const PROXY_STORY = (name: string) => `systems-settings-components-providerproxygroup--${name}`;
const PROXY_PAGE_STORY = "systems-settings-routes-settingsproviders--provider-proxy-connected";
const QUOTA_STORY = (name: string) => `systems-session-components-sessionquotawaitnotice--${name}`;
const SESSION_ACCOUNT_STORY = "systems-session-components-sessioninspector--provider-proxy-account";
const PROXY_COPY = {
  en: {
    states: {
      connected: "Connected",
      "direct-providers": "Connected",
      "turned-off": "Off",
      checking: "Checking…",
      unreachable: "Not reachable",
      "client-key-refused": "Client key refused",
      "management-key-refused": "Management key refused",
      "update-required": "Update required",
      "no-management-key": "Connected",
      "private-address": "Connected",
      "read-only": "Connected",
    },
    cleartext: "This connection is not encrypted",
    exceptions: "Use the direct sign-in",
    disconnect: "Disconnect the provider proxy?",
    route: "Through the provider proxy · 3 of 5 accounts",
    account: "Through the provider proxy",
    quota: {
      "known-time": /^All 3 Codex accounts reached their limit\. .+, in about \d+ minutes\.$/,
      "unknown-time": /No return time yet\.$/,
      "message-waits": /^Your message runs when an account returns, in about \d+ minutes\.$/,
      "resume-off": /Send a message then to continue\.$/,
      "resume-off-message-waits": /Your waiting message runs before it\.$/,
      continuing: "Quota returned. This session continues now.",
      "attempts-ended": /^Codex did not continue after several attempts\./,
    },
  },
  "pt-BR": {
    states: {
      connected: "Conectado",
      "direct-providers": "Conectado",
      "turned-off": "Desligado",
      checking: "Verificando…",
      unreachable: "Sem resposta",
      "client-key-refused": "Chave do cliente recusada",
      "management-key-refused": "Chave de gerenciamento recusada",
      "update-required": "Atualização necessária",
      "no-management-key": "Conectado",
      "private-address": "Conectado",
      "read-only": "Conectado",
    },
    cleartext: "Esta conexão não é criptografada",
    exceptions: "Usar o login direto",
    disconnect: "Desconectar o proxy dos provedores?",
    route: "Pelo proxy dos provedores · 3 de 5 contas",
    account: "Pelo proxy dos provedores",
    quota: {
      "known-time": /^Todas as 3 contas Codex atingiram o limite\. .+, em cerca de \d+ minutos\.$/,
      "unknown-time": /Ainda sem previsão de retorno\.$/,
      "message-waits": /^Sua mensagem será executada quando .+, em cerca de \d+ minutos\.$/,
      "resume-off": /Envie uma mensagem depois disso para continuar\.$/,
      "resume-off-message-waits": /Sua mensagem em espera será executada antes dela\.$/,
      continuing: "A cota voltou. Esta sessão continua agora.",
      "attempts-ended": /^Codex não continuou após várias tentativas\./,
    },
  },
} as const;
const WIDTHS = [2560, 320] as const;
const HEIGHT = 1200;

// One view loads 23 stories on a busy runner.
test.setTimeout(240_000);

test.describe("Provider proxy settings", () => {
  const storybook = serveWebStorybook(STORYBOOK_PORT, {
    story: PROXY_STORY("connected"),
    ready: '[data-testid="settings-provider-proxy"]',
  });

  for (const view of STORY_VIEWS) {
    test(`states the proxy and its routes in ${view.locale}, ${view.theme}`, async ({
      page,
    }, testInfo) => {
      const server = storybook();
      const copy = PROXY_COPY[view.locale];
      const part = (name: string) => page.getByTestId(`settings-provider-proxy-${name}`);
      const { openStory, resize, capture } = await openStoryStage(page, testInfo, server, {
        surface: "provider-proxy",
        view,
      });
      await resize(WIDTHS[0], HEIGHT);
      await waitForStoryModule(server, PROXY_STORY_MODULE_PATH, "ProviderProxyGroup");
      /**
       * At each width, `check` holds, the surface stays in the viewport, and its content stays in
       * the surface.
       */
      const captureFit = async (
        surface: Locator,
        name: string,
        check: (width: number) => Promise<void>
      ) => {
        for (const width of WIDTHS) {
          await resize(width, HEIGHT);
          await check(width);
          await surface.scrollIntoViewIfNeeded();
          await expect
            .poll(() =>
              surface.evaluate(node => {
                const { left, right } = node.getBoundingClientRect();
                return (
                  left >= -1 &&
                  right <= window.innerWidth + 1 &&
                  node.scrollWidth - node.clientWidth <= 1
                );
              })
            )
            .toBe(true);
          await capture(`${name}-${width}`);
        }
      };
      const group = page.getByTestId("settings-provider-proxy");
      const editor = part("editor");

      for (const [story, state] of Object.entries(copy.states)) {
        await openStory(PROXY_STORY(story));
        await captureFit(group, story, () => expect(part("state")).toHaveText(state));
      }

      await openStory(PROXY_STORY("not-connected"));
      await captureFit(group, "not-connected", () => expect(part("connect")).toBeVisible());
      await part("connect").click();
      await page.locator("#settings-provider-proxy-address").fill("http://192.168.1.20:8317");
      await captureFit(editor, "connect-form", () =>
        expect(editor.getByText(copy.cleartext, { exact: true })).toBeVisible()
      );

      await openStory(PROXY_STORY("connected"));
      await part("edit").click();
      await captureFit(editor, "edit-form", () =>
        expect(editor.getByText(copy.exceptions, { exact: true })).toBeVisible()
      );
      // An open form covers the page, so the confirmation needs a new load.
      await openStory(PROXY_STORY("connected"));
      await part("disconnect").click();
      await captureFit(part("disconnect-dialog"), "disconnect", () =>
        expect(page.getByText(copy.disconnect, { exact: true })).toBeVisible()
      );

      await openStory(PROXY_PAGE_STORY);
      const card = page.getByTestId("settings-page-providers-card-claude");
      await captureFit(card, "provider-cards", () => expect(card).toContainText(copy.route));
      await card.click();
      const detail = page.getByTestId("provider-detail-summary");
      await captureFit(detail, "provider-detail", () => expect(detail).toContainText(copy.route));

      // The inspector is a column at the wide width and a drawer at the narrow width.
      await resize(WIDTHS[0], HEIGHT);
      await openStory(SESSION_ACCOUNT_STORY);
      const account = page.getByTestId("ledger-account").last();
      await captureFit(account, "session-account", async width => {
        await expect(page.locator('[data-slot="detail-inspector"]')).toHaveAttribute(
          "data-mode",
          width === 320 ? "drawer" : "inline"
        );
        await expect(account).toContainText(copy.account);
      });

      const notice = page.getByTestId("session-quota-wait");
      for (const [story, text] of Object.entries(copy.quota)) {
        await openStory(QUOTA_STORY(story));
        await captureFit(notice, `quota-${story}`, () =>
          expect(page.getByTestId("session-quota-wait-text")).toHaveText(text)
        );
      }
    });
  }
});
