# compozy-bridge

Expo native module for the CompozyOS phone app. It owns every credential, so JavaScript never
holds a cloud token or a computer credential (Safety Invariant 10).

| Part                                       | iOS                                                                 | Android                                                      |
| ------------------------------------------ | ------------------------------------------------------------------- | ------------------------------------------------------------ |
| Device signing key (P-256, non-exportable) | Secure Enclave (software key on the simulator)                      | Android Keystore, StrongBox when present                     |
| Cloud access and refresh tokens            | Keychain, after first unlock, this device only                      | EncryptedSharedPreferences                                   |
| Push key (ECDH, for notification text)     | Secure Enclave, shared access group with the NSE                    | software key wrapped by a Keystore AES-GCM key               |
| Approval keys (P-256, for 1Password items) | Secure Enclave, a biometric check for each signature                | Android Keystore, a strong biometric for each signature      |
| Provider sign-in                           | `ASWebAuthenticationSession` (ephemeral) and the native Apple sheet | Custom Tab (ephemeral where supported) and App Link callback |
| Computer transport                         | `Mobilebridge.xcframework` (gomobile)                               | `mobilebridge.aar` (gomobile)                                |

## JavaScript API

- `cloudFetch(path, init)` calls a Compozy Cloud `/v1/*` route. Native code adds the access token
  and a DPoP proof, and refreshes the token single-flight. Token routes are refused.
- `bridgeFetch(computerId)` returns a `fetch` for `@compozy/client`. Use `BRIDGE_BASE_URL` as the
  client base URL. Requests travel through the pinned inner-TLS tunnel (ADR-002).
- `openBridgeStream(computerId, path, lastEventId, onEvent, handlers)` opens an SSE stream. Go
  resumes with `Last-Event-ID` after a drop or `suspendBridge()`.
- `suspendBridge()` stops the work of a visible app. A read in progress fails with the code
  `suspended`, and streams wait for `resumeBridge()`. A write in progress (every method except `GET`
  and `HEAD`) has 20 seconds to finish, and then it also fails with `suspended`. Each tunnel closes
  after its last call. iOS keeps the app running for that time with a background task. A new call
  while suspended opens a tunnel for itself only.
- Sign-out ends calls with the code `forgotten`. The codes `suspended` and `forgotten` say nothing
  about the computer.
- `CompozyBridge.beginAuthorize`, `openAuthSession`, `completeAuthorize`, `signInWithApple`, and
  `submitReauthEmailCode` run sign-in and re-authentication. `signOut()` revokes this device with
  `DELETE /v1/devices/{self}` and deletes keys and tokens whatever the result is. It first writes a
  mark on the phone, and the revoke gets 10 seconds in total. When the app stops halfway, the next
  `getSession()` finds the mark and answers signed out at once. Native code then tries the revoke
  one more time and deletes the keys and tokens.
- `generatePushKey`, `pushPublicKey`, `signPushAttestation`, and `deletePushKey` serve push
  registration (`src/platform/notifications/push-registration.ts` in the app).
- `createApprovalKey`, `approvalKeyState`, `signWithApprovalKey`, and `deleteApprovalKey` serve the
  approval of 1Password items. See "Approval keys".
- `setVisibleSession(computerId, sessionId)` stops Android notifications of the session on the screen.
- `deliveredNotifications()` and `dismissNotifications(eventIds)` list and remove the notifications
  that Android shows now. On iOS the app uses `expo-notifications` for both.
- `setLocale(locale)` stores the language of the app for the native code that draws notifications.
- The event `pushToken` reports a new Firebase token. iOS reports its token through
  `expo-notifications`.

## Approval keys

A phone that approves the use of 1Password items has one key for each computer. It is not the device
key.

- Each signature needs a new biometric check. The passcode or the screen lock is not sufficient.
- A change of the enrolled biometrics makes the key invalid. `approvalKeyState` then answers
  `invalid`, and the user must set up approvals again.
- JavaScript builds the signed text with the pure functions of `src/approval-key.ts`. Native code
  shows the system check and returns only the signature.
- A cancelled check rejects with `approval_cancelled`. It is a normal result, and the app sends
  nothing.
- A sign-out, a new sign-in and a remote revocation delete every approval key.
- The iOS simulator has no Secure Enclave. Its software key signs without a system check, so an E2E
  flow can approve there. Test the check itself on a phone.

`internal/remoteproto/testdata/credential_approval.json` holds the byte vectors that the computer and
this module share.

## Notifications

The computer encrypts the text of a notification for the push key of the phone (ADR-004). Native code
decrypts it, because the app often does not run at that time. When a step fails, a generic title
shows. No part logs the payload, the text, the token, or the key.

| Part             | iOS                                                       | Android                                     |
| ---------------- | --------------------------------------------------------- | ------------------------------------------- |
| Receive and draw | `notification-service/`, a Notification Service Extension | `PushMessagingService`, `PushNotifications` |
| Decrypt          | `PushEnvelope.swift`                                      | `PushEnvelope.kt`                           |
| Select the words | `AlertText.swift`                                         | `AlertText.kt`                              |
| Remove an answer | `ios/PushDismissal.swift`, when iOS wakes the app         | `PushNotifications`                         |
| Open the screen  | the `compozy` object of the payload                       | a `compozy://notification?…` link with IDs  |

The config plugin adds the extension target `CompozyNotifications` with the bundle ID
`<bundle ID>.notifications`. The extension can read only the shared Keychain group, which holds only
the push key and the language of the app. Both `PushEnvelope` files must open the same envelopes. The interop tests in
`sdk/mobilebridge/interop` check them against envelopes from `internal/mobilepush`.

### Language

The phone selects the words. The computer seals the session title and the request. It sends no body
when there is no request text, and the phone then shows the body of the event kind. The cloud sends
the kind and the computer name.

- The words are in the catalog `packages/i18n/messages/mobile_notifications` (`alert_*` and
  `channel_*`). `plugin/alertText.js` copies them into the native projects at prebuild, so a changed
  word needs a new native build.
- `src/platform/notifications/native-notifications.ts` calls `setLocale` at the start of the app and
  after each change of the language. The value is `en` or `pt-BR`, never "system".
- The place of the value is `compozy.locale`. iOS keeps it in the shared Keychain group, in the service
  `com.compozy.app.bridge`. Android keeps it in the preferences `com.compozy.bridge.notifications`.
- Without a stored value, native code uses the language of the phone.
- When the iOS extension does not run, iOS translates the title key of the cloud from
  `Localizable.strings`. It then uses the language of the phone, not the one of the app.

`docs/qa/scenarios/ET-mobile-push-notifications.md` holds the walk on real phones, with the steps for
a locked phone.

## gomobile bindings

The native build needs the gomobile bindings of `sdk/mobilebridge`. An EAS build creates them:
its `eas-build-pre-install` hook runs `scripts/build-mobilebridge.sh`, which uses the same pinned
gomobile version as the `mobilebridge` CI job. The hook runs before `pod install`, because CocoaPods
must find the framework.

For a local build, use the bindings in `sdk/mobilebridge/build/`, or a downloaded CI artifact:

```sh
bun run --cwd mobile/modules/compozy-bridge link-mobilebridge
# or, with a downloaded CI artifact:
COMPOZY_MOBILEBRIDGE_DIR=/path/to/artifact bun run --cwd mobile/modules/compozy-bridge link-mobilebridge
```

The config plugin (`app.plugin.js`) links the AAR into the Android app and adds the iOS
entitlements. `mobile/app.config.ts` registers it. Expo autolinking finds the module in
`mobile/modules/`, and `mobile/tsconfig.json` maps the import name `compozy-bridge`.

| Variable                                | Default                                 |
| --------------------------------------- | --------------------------------------- |
| `EXPO_PUBLIC_COMPOZY_CLOUD_URL`         | `https://cloud.compozy.com`             |
| `EXPO_PUBLIC_COMPOZY_AUTH_REDIRECT_URI` | `https://app.compozy.com/auth/callback` |

The plugin writes both values into the native project. JavaScript reads the redirect from the same
variable, so set it for `expo prebuild` and for the bundler.

## Operator provisioning

- Apple: Sign in with Apple and Associated Domains on each bundle ID. The
  `apple-app-site-association` file on `app.compozy.com` lists each `<team ID>.<bundle ID>` in
  `applinks` (path `/auth/callback`) and in `webcredentials`. The iOS sign-in sheet needs
  `webcredentials`.
- Apple, for notifications: Push Notifications and Keychain Sharing on each bundle ID, one more bundle
  ID `<bundle ID>.notifications` for each variant, and one APNs authentication key for the cloud.
- Firebase: one project with one Android app for each package (`com.compozy.app`,
  `com.compozy.app.preview`, `com.compozy.app.dev`). Store its `google-services.json` as the EAS file
  variable `GOOGLE_SERVICES_JSON` in each EAS environment. The file must not enter Git.
- Android: `assetlinks.json` on `app.compozy.com` with the release and upload signing certificate
  fingerprints.
- Cloud: `COMPOZY_CLOUD_MOBILE_REDIRECT_URIS` includes `https://app.compozy.com/auth/callback`.
