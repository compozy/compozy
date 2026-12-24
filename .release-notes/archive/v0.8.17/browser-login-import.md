---
title: Import your Chrome logins
type: feature
---

- On a Mac with Google Chrome, **Browser** can import your Chrome logins. Select **Import from Chrome** on the start view. The logins go to **Default** and **Agents**, and your agents can use these accounts.
- **Keep in sync** copies later changes from Chrome. **Choose sites** limits the import. **Remove imported logins** takes the logins back from every browser profile that received them.
- When an agent requests a sign-in, you can answer with **Import from Chrome** on the request card.
- The import needs the CompozyOS desktop app and the daemon that comes with it. See [Chrome logins](https://compozy.com/docs/browser/chrome-logins) for the requirements and the limits of the protection.

## Migration notes

- `browser.cookie_import_enabled` is now `true` by default. CompozyOS reads nothing from Chrome before you start an import. An explicit `false` stays.
- On a Mac, the desktop app now encrypts its cookies. Do not go back to an earlier version of the app. An earlier version cannot read the encrypted cookies and can damage its cookie store.
- `compozy browser profiles import`, `compozy browser profiles import-sources` and their API routes are deprecated. They name the replacement and leave in v0.10.0. No release could complete an import with them.
