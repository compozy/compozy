# App Store Connect — App Privacy answers

Source: mobile-app spec → High-Level Technical Constraints → Privacy, and the Compozy privacy
policy at https://compozy.com/legal/privacy. The answers cover the app and every SDK in the
production build.

## Tracking

| Question                                                   | Answer |
| ---------------------------------------------------------- | ------ |
| Do you or your third-party partners use data for tracking? | No     |
| Does the app request App Tracking Transparency permission? | No     |

The app has no analytics SDK, no advertising SDK, and no advertising identifier (IDFA).

## Data collected

Every type below is **linked to the user** and **not used for tracking**.

| Data type (Apple category)    | Purposes          | Why the app collects it                                                                                                               |
| ----------------------------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Contact Info → Email Address  | App Functionality | The Compozy Cloud account identifies the user by the verified email from Apple, Google, or GitHub sign-in.                            |
| Contact Info → Name           | App Functionality | Optional. Stored only when the sign-in provider shares a display name. Declare it while the cloud keeps it.                           |
| Identifiers → User ID         | App Functionality | The Compozy Cloud account ID and the provider subject ID.                                                                             |
| Identifiers → Device ID       | App Functionality | The device ID of the phone and its APNs push token. The cloud uses them for sign-in, revocation, and push.                            |
| Location → Coarse Location    | App Functionality | Approximate city and country, from the IP address at sign-in. The cloud keeps them in the security log and in the new sign-in notice. |
| Other Data → Other Data Types | App Functionality | The phone model, the platform, and the notification preferences. The device list and push use them.                                   |
| Purchases → Purchase History  | App Functionality | The App Store subscription (original transaction ID, product, state) through RevenueCat. It sets Compozy Pro.                         |

## Data not collected

Answer "not collected" for every other category. The cases that a reviewer can ask about:

| Data                                                                                                 | Why it is not collected                                                                                                                                                                                                                                                                                                                                             |
| ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| User Content → Photos or Videos                                                                      | Images that the user attaches go inside the pinned inner TLS tunnel to the user's own computer. Cloudflare carries ciphertext. Compozy Cloud does not receive them. The app re-encodes images to JPEG on the phone and removes EXIF data.                                                                                                                           |
| User Content → Other User Content (prompts, transcripts, answers)                                    | Same tunnel. The content stays on the user's computer. The app keeps an encrypted session-list snapshot on the phone for offline display and deletes it on sign-out.                                                                                                                                                                                                |
| Notification text                                                                                    | The computer encrypts each push payload for one phone (JWE, ECDH-ES + A256GCM). Compozy Cloud and Apple see ciphertext, a generic text, and routing IDs (event, session, project, request). The cloud deletes the ciphertext at delivery or after 10 minutes and the routing record 24 hours later. The phone decrypts the text.                                    |
| Precise Location, Contacts, Health, Browsing History, Search History, Sensitive Info, Financial Info | The app does not read or send these.                                                                                                                                                                                                                                                                                                                                |
| Usage Data, Diagnostics                                                                              | No analytics SDK. No crash reporter that captures screen content. The app keeps the last error of its screens encrypted on the phone, without session content, and never sends it. The user can copy it from Settings and send it to support. If the production build adds a crash reporter, declare Diagnostics → Crash Data for App Functionality before release. |

## Privacy manifest

`ios.privacyManifests` in `mobile/app.config.ts` declares the data types of this page in the
`PrivacyInfo.xcprivacy` of the app. Change both in the same commit. The manifest also declares the
required reasons of the code that has no manifest of its own:

| API category   | Reason   | Code that uses it                                                                                               |
| -------------- | -------- | --------------------------------------------------------------------------------------------------------------- |
| User defaults  | `CA92.1` | `expo-updates` reads and writes its configuration override, also when updates are off.                          |
| File timestamp | `C617.1` | `expo-modules-core` reads the size of its log file in the app container.                                        |
| Boot time      | `35F9.1` | The Go runtime in `Mobilebridge.xcframework` calls `mach_absolute_time` for its timers and for the time limits. |

At `pod install`, React Native adds the reasons of its own code and of each pod that has a
manifest. `expo-file-system` adds the disk space reasons in this way. The Swift code of
`mobile/modules` uses no API of these categories.

The **Mobile native** workflow prints the manifest of the compiled app and fails when a declaration
of this page is missing. After you add a native package, read that output. If the package has no
manifest and uses one of these APIs, add its reason to `app.config.ts` and to the table.

## Permissions and usage text

| Permission    | When the app asks                           | Usage text (`Info.plist`)                                                                           |
| ------------- | ------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| Camera        | First time the user takes a photo to attach | `NSCameraUsageDescription`: "Take a photo to attach to a session prompt."                           |
| Face ID       | First app lock or a sensitive action        | `NSFaceIDUsageDescription`: "CompozyOS uses Face ID to unlock the app and to confirm your answers." |
| Notifications | After sign-in, before the first computer    | System prompt. No custom text.                                                                      |
| Photo library | Never                                       | The app uses the system photo picker. It needs no library permission.                               |

`mobile/locales/<language>.json` owns the usage text in each language. The table shows the English
text. If the shipped text differs, the shipped text wins. Update this file in the same change.

## Account deletion

The app deletes the account in Settings → Account → Delete account (guideline 5.1.1(v)). The
cloud revokes the phone's tokens and its push registration. A store subscription stays active
until the user cancels it in the store. The app says so before the user confirms.
