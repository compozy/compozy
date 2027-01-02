type Texts = Record<string, string>;

// The config plugin is CommonJS: Expo loads it without a build.
const { alertTexts, withAlertTitles } = require("../../plugin/alertText") as {
  alertTexts(): Record<string, Texts>;
  withAlertTitles<T extends object>(config: T, texts: Record<string, Texts>): T;
};

// The kinds of `internal/remoteproto/push_relay.go` that show an alert.
const KINDS = ["needs_you", "finished", "notice", "reminder", "test"];

describe("alert text of the native code", () => {
  test("every language has the title of each kind that the cloud names by key", () => {
    const texts = alertTexts();
    expect(Object.keys(texts)).toEqual(["en", "pt-BR"]);
    const { locales } = withAlertTitles({ locales: {} }, texts) as unknown as {
      locales: Record<string, { ios: { "Localizable.strings": Texts } }>;
    };
    for (const locale of Object.keys(texts)) {
      const titles = locales[locale]?.ios["Localizable.strings"] ?? {};
      for (const kind of KINDS) {
        // `internal/cloud/push/apns.go` sends the computer name as the only argument.
        expect(titles[`mobile_notifications_alert_${kind}`]).toContain("%@");
        expect(titles[`mobile_notifications_alert_${kind}_anonymous`]).toMatch(
          /^CompozyOS: [^%{]+$/
        );
      }
      expect(Object.keys(titles)).toHaveLength(KINDS.length * 2);
    }
    expect(locales["pt-BR"]?.ios["Localizable.strings"].mobile_notifications_alert_needs_you).toBe(
      "%@ precisa de você"
    );
  });

  test("the extension and the Android service have a body for an alert without a request text", () => {
    for (const words of Object.values(alertTexts())) {
      expect(words.alert_needs_you_body).toBeTruthy();
      expect(words.alert_finished_body).toBeTruthy();
      expect(words.alert_reminder_body).toBeTruthy();
      expect(words.alert_notice_body).toBeTruthy();
      // The name of each Android channel.
      expect(words.channel_notice).toBeTruthy();
    }
  });

  test("keeps the texts that the app config already has", () => {
    const own = {
      NSCameraUsageDescription: "Tire uma foto.",
      "Localizable.strings": { own: "Meu" },
    };
    const { locales } = withAlertTitles({ locales: { "pt-BR": { ios: own } } }, alertTexts());
    expect(locales["pt-BR"].ios).toMatchObject(own);
  });
});
