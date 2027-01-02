# Store submission assets

This folder holds the text and answers for the App Store and Google Play submissions of the
CompozyOS phone app (`com.compozy.app`). The owning spec is the mobile-app spec, slice S11.

The app UI and the store listings exist in English (`en-US`) and Brazilian Portuguese (`pt-BR`). The
`pt-BR` listings use the labels that the app shows in Portuguese (`packages/i18n/messages/mobile_*`).

| File                                                                         | Content                                            |
| ---------------------------------------------------------------------------- | -------------------------------------------------- |
| [`app-store/en-US.md`](app-store/en-US.md)                                   | App Store Connect listing text, `en-US`            |
| [`app-store/pt-BR.md`](app-store/pt-BR.md)                                   | App Store Connect listing text, `pt-BR`            |
| [`google-play/en-US.md`](google-play/en-US.md)                               | Play Console store listing text, `en-US`           |
| [`google-play/pt-BR.md`](google-play/pt-BR.md)                               | Play Console store listing text, `pt-BR`           |
| [`privacy/app-store-privacy-labels.md`](privacy/app-store-privacy-labels.md) | App Store Connect App Privacy answers              |
| [`privacy/play-data-safety.md`](privacy/play-data-safety.md)                 | Play Console Data safety answers                   |
| [`review-notes.md`](review-notes.md)                                         | Review notes template with the two review accounts |
| [`screenshots.md`](screenshots.md)                                           | Screenshot shot list, sizes, and captions          |

## Shared values

| Field                  | Value                                                         |
| ---------------------- | ------------------------------------------------------------- |
| App name               | CompozyOS                                                     |
| Bundle ID / package    | `com.compozy.app`                                             |
| Seller / developer     | Compozy, LLC                                                  |
| Primary category       | Developer Tools (App Store), Tools (Google Play)              |
| Secondary category     | Productivity (App Store only)                                 |
| Minimum OS             | iOS 17.4, Android 8.0 (API 26)                                |
| Products               | `compozy_pro_monthly`, `compozy_pro_annual`                   |
| Entitlement            | `pro` (RevenueCat)                                            |
| List price (US)        | USD 9.99 per month, USD 79.99 per year                        |
| Other countries        | Store price tiers at parity with the USD list price           |
| Family Sharing         | Off                                                           |
| Marketing URL          | https://compozy.com                                           |
| Support URL            | https://compozy.com/docs/computers/phone-app                  |
| Support email          | support@compozy.com                                           |
| Privacy policy URL     | https://compozy.com/legal/privacy                             |
| Terms of use (EULA)    | https://compozy.com/legal/terms                               |
| Account deletion (web) | https://compozy.com/docs/account/security#delete-your-account |

## Rules for this text

- Do not put purchase links, Stripe prices, or "buy on the web" text in any store field (App Store
  guideline 3.1.1, Google Play Payments policy).
- Do not name other mobile platforms in App Store text (guideline 2.3.10). Do not name iOS or the
  App Store in Play text.
- Do not put third-party trademarks (Claude Code, Codex, Cursor) in keywords or the app name.
  The description can name them to state compatibility.
- Do not claim that Compozy Cloud carries session traffic. Cloudflare carries it as ciphertext.
  Compozy Cloud relays only push messages.
- Keep the field limits that each file states. Count characters before you paste.
- Use the product terms in `COPY.md` → Phone App Terms and `docs/_memory/glossary.md`.

## Before submission

The [release runbook](../../docs/runbooks/mobile-release.md) makes the build and sends it to testers. Complete this list before you move that build to production.

The owner completes these items. They are not in this repository.

1. Fill every `{{placeholder}}` in [`review-notes.md`](review-notes.md) in App Store Connect and
   Play Console only. Do not commit credentials.
2. Confirm that the live privacy policy at `/legal/privacy` names Apple (sign-in, push), Google push
   (FCM), RevenueCat, and the store purchase records. The store answers in [`privacy/`](privacy/)
   must match the policy.
3. Confirm the export compliance answer. `mobile/app.config.ts` sets
   `ITSAppUsesNonExemptEncryption: false`, so App Store Connect does not ask the questions for each
   build. The app uses TLS, JWE (ECDH-ES + A256GCM) for push payloads, and Secure Enclave or Android
   Keystore keys. The owner must confirm that this use is exempt.
4. Complete the age rating questionnaires. The app shows text that AI agents write on the
   user's own computer. It has no user-to-user chat and no public content.
5. Capture the screenshots in [`screenshots.md`](screenshots.md) from a production build that
   uses the demo account.
