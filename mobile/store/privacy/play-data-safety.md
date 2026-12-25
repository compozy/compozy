# Play Console — Data safety answers

Source: mobile-app spec → High-Level Technical Constraints → Privacy, and the Compozy privacy
policy at https://compozy.com/legal/privacy. The answers cover the app and every SDK in the
production build.

## Data collection and security

| Question                                                              | Answer                                                        |
| --------------------------------------------------------------------- | ------------------------------------------------------------- |
| Does your app collect or share any of the required user data types?   | Yes                                                           |
| Is all of the user data collected by your app encrypted in transit?   | Yes                                                           |
| Do you provide a way for users to request that their data is deleted? | Yes                                                           |
| Account deletion URL (web)                                            | https://compozy.com/docs/account/security#delete-your-account |

The app deletes the account in Settings → Account → Delete account. Users without the app delete
it from the CompozyOS desktop app or with `compozy account delete`. A user who cannot sign in sends a
request to privacy@compozy.com. The web page above tells how.

## Data types

No data is **shared** with third parties. Apple, Google (FCM), RevenueCat, and the Compozy Cloud
sub-processors act as service providers for Compozy, LLC. No data is collected for advertising,
marketing, analytics, or personalization.

| Category → Type                           | Collected | Shared | Ephemeral | Required or optional | Purposes                                   |
| ----------------------------------------- | --------- | ------ | --------- | -------------------- | ------------------------------------------ |
| Personal info → Email address             | Yes       | No     | No        | Required             | App functionality, Account management      |
| Personal info → Name                      | Yes       | No     | No        | Optional             | Account management                         |
| Personal info → User IDs                  | Yes       | No     | No        | Required             | App functionality, Account management      |
| Device or other IDs → Device or other IDs | Yes       | No     | No        | Required             | App functionality                          |
| Financial info → Purchase history         | Yes       | No     | No        | Optional             | App functionality, Account management      |
| Location → Approximate location           | Yes       | No     | No        | Required             | Fraud prevention, security, and compliance |

Notes for each row:

- **Email address**: the verified email from Apple, Google, or GitHub sign-in.
- **Name**: only when the sign-in provider shares a display name. Remove this row if the cloud
  stops storing it.
- **User IDs**: the Compozy Cloud account ID and the provider subject ID.
- **Device or other IDs**: the device ID of the phone and its FCM registration token. The cloud
  uses them for sign-in, revocation, and push.
- **Purchase history**: the Google Play subscription (purchase token, product, state) through
  RevenueCat. It sets Compozy Pro. An account with Pro from another source needs no purchase.
- **Approximate location**: the city and country from the IP address at sign-in. The cloud keeps them
  in the security log and in the new sign-in notice. The app asks for no location permission.

The cloud also stores the phone model and the platform for the device list. The Play form has no data
type for them.

## Data types not collected

| Data                                                                     | Why it is not collected                                                                                                                                                                                                                                                                                                                                    |
| ------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Photos and videos                                                        | Attached images go end to end encrypted inside the pinned inner TLS tunnel to the user's own computer. Cloudflare carries ciphertext. Compozy Cloud does not receive them. The app removes EXIF data before upload.                                                                                                                                        |
| Messages, other user-generated content                                   | Prompts, transcripts, and answers use the same tunnel and stay on the user's computer.                                                                                                                                                                                                                                                                     |
| Notification text                                                        | The computer encrypts each push payload for one phone (JWE, ECDH-ES + A256GCM). Compozy Cloud and Google see ciphertext, a generic text, and routing IDs. The cloud deletes the ciphertext at delivery or after 10 minutes and the routing record 24 hours later.                                                                                          |
| Precise location, contacts, calendar, files, health, web browsing, audio | The app does not read or send these.                                                                                                                                                                                                                                                                                                                       |
| App activity, app info and performance                                   | No analytics SDK. No crash reporter that captures screen content. The app keeps the last error of its screens encrypted on the phone, without session content, and never sends it. The user can copy it from Settings and send it to support. If the production build adds a crash reporter, declare App info and performance → Crash logs before release. |

## Permissions

| Android permission                 | Why                                                   |
| ---------------------------------- | ----------------------------------------------------- |
| `INTERNET`                         | Connect to Compozy Cloud and to the user's computers. |
| `POST_NOTIFICATIONS` (Android 13+) | Show Needs you and Finished notifications.            |
| `CAMERA`                           | Take a photo to attach to a session prompt.           |
| `USE_BIOMETRIC`                    | App lock and confirmation of sensitive actions.       |
| `com.android.vending.BILLING`      | Google Play Billing for Compozy Pro.                  |

The app uses the Android photo picker. It asks for no storage or media permission. The app
manifest owns this list. If the shipped manifest differs, update this file in the same change.
