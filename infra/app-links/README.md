# App links

These files connect `app.compozy.com` to the phone app. The [edge Worker](../cloud-edge/README.md#app-links) serves them.

| File                                     | System  | Holds                                                                                                  |
| ---------------------------------------- | ------- | ------------------------------------------------------------------------------------------------------ |
| `.well-known/apple-app-site-association` | iOS     | The app IDs of `com.compozy.app` and `com.compozy.app.preview`, for links and for the sign-in callback |
| `.well-known/assetlinks.json`            | Android | The two package names, each with the SHA-256 fingerprint of its signing certificate                    |

A wrong value stops the sign-in of installed apps. Apple also keeps a copy of its file on its own servers, so a correction can take up to one day.

Keep the exact bytes. No formatter changes these files. UT-028 in `../cloud-edge/__tests__/worker.test.ts` holds the SHA-256 of each file. Change it in the same commit as the file.

Google Play signs the production app with its own key. `assetlinks.json` must hold the fingerprint of that key, from Play Console → App integrity.
