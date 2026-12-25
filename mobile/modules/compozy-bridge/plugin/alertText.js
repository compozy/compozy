// The words that native code draws in a notification, from the message catalog of the app. The app
// does not run at that time, so a build copies the words to a place that native code can read:
// - iOS extension: the dictionary `CompozyAlertText` of its Info.plist.
// - Android: the asset `compozy_alert_text.json`. A store bundle removes the string resources of
//   the languages that the phone does not use, and the user can select another language in the app.
// - iOS, when the extension fails: `Localizable.strings`. The cloud sends the key of the title
//   (internal/cloud/push/apns.go).
const fs = require("node:fs");
const path = require("node:path");

const CATALOG = path.join(__dirname, "../../../../packages/i18n");
const DOMAIN = "mobile_notifications_";
const TITLE = /^alert_.*(?<!_body)$/;

function readJson(file) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

/** `{ [locale]: { alert_needs_you: "{computer} needs you", … } }`, with the base language first. */
function alertTexts() {
  const { base, names } = readJson(path.join(CATALOG, "src/locale-registry.json"));
  const others = Object.keys(names).filter(locale => locale !== base);
  return Object.fromEntries(
    [base, ...others.sort()].map(locale => {
      const messages = readJson(
        path.join(CATALOG, "messages/mobile_notifications", `${locale}.json`)
      );
      const texts = Object.entries(messages)
        .map(([key, text]) => [key.slice(DOMAIN.length), text])
        .filter(([key]) => /^(alert|channel)_/.test(key));
      return [locale, Object.fromEntries(texts)];
    })
  );
}

/** The titles that iOS selects by key, in the format of `Localizable.strings`. */
function localizableStrings(texts) {
  return Object.fromEntries(
    Object.entries(texts)
      .filter(([key]) => TITLE.test(key))
      .map(([key, text]) => [`${DOMAIN}${key}`, text.replace("{computer}", "%@")])
  );
}

/** Adds the titles to the `locales` of the app config and keeps the entries that it has. */
function withAlertTitles(config, texts) {
  const locales = { ...config.locales };
  for (const [locale, words] of Object.entries(texts)) {
    // An entry is an object or the path of a JSON file in the project.
    const entry = locales[locale] ?? {};
    const current =
      typeof entry === "string"
        ? readJson(path.resolve(config._internal?.projectRoot ?? process.cwd(), entry))
        : entry;
    locales[locale] = {
      ...current,
      ios: {
        ...current.ios,
        "Localizable.strings": {
          ...current.ios?.["Localizable.strings"],
          ...localizableStrings(words),
        },
      },
    };
  }
  config.locales = locales;
  return config;
}

module.exports = { alertTexts, localizableStrings, withAlertTitles };
