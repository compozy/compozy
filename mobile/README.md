# CompozyOS mobile app

The CompozyOS app for iPhone and Android phones. It uses Expo SDK 58, Expo Router, and Uniwind.

Run `bun install` once at the repository root. Then run every command below from `mobile/`.

## Look at the screens

The gallery shows every screen and primitive of the app, in each of its states. It needs no account, no daemon, and no native build.

```sh
bun run storybook:go
```

Open the link in Expo Go on a phone, or press `i` or `a` for a simulator. The gallery runs in place of the app, on the same phone.

- **Screens** holds sign-in, the paywall, the tab bar, Sessions, one session with its transcript and composer, the messages between its agents, New session, Computers with its setup guide, app lock, the account sheet, Settings with its notification switches, Delete account, and the notification prompt and texts.
- **Primitives** holds the building blocks of `src/components/ui`.
- The control in the top corner changes the theme: System, Light, Dark.

Expo Router and the system draw the real headers, sheets, and tab bar. In the gallery, drawings take their place (`src/gallery/screen-frames.tsx`).

`bun run storybook` opens the same gallery without the `--go` option, for a phone that has the development build.

If the gallery shows the app, or the app shows the gallery, Metro served an old bundle. Start again with `--clear`, for example `bun run storybook:go --clear`.

### Add a story

Put `<component>.stories.tsx` next to the component. Metro finds it at the next start.

- Use the title `Screens/<name>` or `Primitives/<name>`. Add a new screen to `storySorts` in `.rnstorybook/main.ts`.
- Set `parameters: { gallery: "screen" }` for a component that fills the phone.
- Give the component its state through props. A story must not need Expo Router, the network, or the native bridge.

## Run the app

| Command                    | Use it for                                               |
| -------------------------- | -------------------------------------------------------- |
| `bun run start:go`         | Expo Go. All data comes from fixtures.                   |
| `bun run start:dev-client` | The development build, with the app's own native code.   |
| `bun run ios`              | Build and run the development build on an iOS simulator. |
| `bun run android`          | Build and run the development build on Android.          |

Expo Go has no Face ID permission text for this app and does not include custom native modules. Test app lock, universal links, and the native bridge in a development build.

`src/data/app-data-source.ts` selects the data: fixtures in Expo Go, and `compozy-bridge` in every build of the app. A local build needs the Go bindings of the bridge first. See `modules/compozy-bridge/README.md`.

### Fixtures

The fixture data source (`src/data/fixture-data-source.ts`) reads these variables at bundle time:

| Variable                                   | Values                                                                   |
| ------------------------------------------ | ------------------------------------------------------------------------ |
| `EXPO_PUBLIC_COMPOZY_FIXTURE_PLAN`         | `free` opens the paywall. Any other value is a Pro account.              |
| `EXPO_PUBLIC_COMPOZY_FIXTURE_SIGN_IN`      | `success`, `cancelled`, `offline`, `account_suspended`, `rate_limited`.  |
| `EXPO_PUBLIC_COMPOZY_FIXTURE_REVOKE_FAILS` | `true` makes the server part of sign-out fail.                           |
| `EXPO_PUBLIC_COMPOZY_FIXTURE_PURCHASE`     | `cancelled`, `pending`, `failed`, `not_confirmed`. The default succeeds. |
| `EXPO_PUBLIC_COMPOZY_FIXTURE_COMPUTERS`    | `setup` shows the setup guide until a computer turns on phone access.    |

```sh
EXPO_PUBLIC_COMPOZY_FIXTURE_PLAN=free bun run start:go
```

## Theme

`packages/ui` owns the color, type, and radius tokens. `bun run theme` writes them to `src/theme/` in a form that React Native reads. `make codegen` runs it too, and `make codegen-check` fails when the files are out of date. Do not edit the generated files.

`src/theme/phone.css` holds what the phone sets on its own: the type scale, the two typefaces, and the corners of sheets and docks. Edit it by hand.

The app uses Figtree and Geist Mono as static files, one family for each typeface. The `expo-font` plugin in `app.config.ts` embeds them in a build. Expo Go has no embedded files, so `src/theme/fonts.ts` loads the same files there. After you add a face, change both places and make a new build.

`src/theme/code-colors.ts` holds the syntax colors of the web theme pair (`vitesse-light` and `vitesse-dark`, with the contrast corrections of `packages/ui/src/lib/code-themes.ts`). Prism splits the code, because it needs no WASM and no native module. To add a language, load its Prism file in `src/components/ui/code-grammar.ts`. Then add its differences to `code-inks.ts`.

`assets/tabs/` holds the tab bar glyphs as template images, because the system tab bar takes no React component. They are the Lucide icons of `src/features/shell/tabs.ts` at 23 pt with a stroke of 1.75. When you change an icon there, replace its three images too.

## Agent heads

`packages/ui/src/agent-looks` owns the drawings of the agent characters. `bun run heads` writes each head, in each mood, to `src/components/ui/agent-heads.generated.json`. `make codegen` runs it too, and `make codegen-check` fails when the file is out of date. Do not edit the file, and do not draw a head in this app. `src/components/ui/agent-head-format.ts` describes the format.

## Languages

The app uses the catalogs of `packages/i18n`, in the `mobile_*` domains. Run `bun run i18n` at the repository root after you change one. Metro, Jest, and TypeScript read the generated modules, so they fail without them.

`src/features/language/language-device.ts` gives the package the storage and the languages of the phone. The choice stays on the phone after a sign-out. Expo selects one React for the bundle, and `jest.config.js` does the same for the tests, because `packages/i18n` has its own version.

## Welcome screen

`src/features/auth/welcome/` draws the art of the welcome screen and of the paywall. `@shopify/react-native-skia` draws the wave with one shader (`wave-shader.ts`). The agents are SVG faces that move on the UI thread. `scene-math.ts` holds the same wave formula for them: change both together.

The native splash and the first frame of the welcome screen are equal: the symbol at 132 pt on black. Change `app.config.ts` and `scene-math.ts` together. Expo Go shows its own splash, so check this step in a build. The entrance plays only when the app starts without a session.

## Layout

| Path                 | Holds                                                               |
| -------------------- | ------------------------------------------------------------------- |
| `src/app/`           | Expo Router routes. A route connects data to a screen, and no more. |
| `src/features/`      | Screens and their rules, one directory for each area.               |
| `src/components/ui/` | Primitives.                                                         |
| `src/data/`          | The data contracts, the fixtures, and the selection of the source.  |
| `src/platform/`      | The data source over the native bridge and Compozy Cloud.           |
| `modules/`           | `compozy-bridge`, the native module that holds every credential.    |
| `src/gallery/`       | Frames and controls that only the gallery uses.                     |
| `store/`             | App Store and Google Play text, answers, and submission checks.     |

## Builds

`eas.json` has three variants. Each one has its own name, bundle ID, and link scheme, so one phone can hold all three. The `e2e` profile builds the preview variant against the staging cloud, for the flows in `.maestro/`.

| Variable                                     | Holds                                                                                                   |
| -------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `APP_VARIANT`                                | `development`, `preview`, or `production`. `eas.json` sets it.                                          |
| `COMPOZY_EAS_PROJECT_ID`                     | The EAS project. EAS builds need it.                                                                    |
| `COMPOZY_APPLE_TEAM_ID`                      | The Apple team that signs the iOS app.                                                                  |
| `GOOGLE_SERVICES_JSON`                       | The path of `google-services.json`. Use an EAS file variable. Without it, Android gets no notification. |
| `EXPO_PUBLIC_COMPOZY_REVENUECAT_IOS_KEY`     | The public RevenueCat key of the App Store app (`appl_…`).                                              |
| `EXPO_PUBLIC_COMPOZY_REVENUECAT_ANDROID_KEY` | The public RevenueCat key of the Google Play app (`goog_…`).                                            |

Set `GOOGLE_SERVICES_JSON` also in the shell that runs `eas build` for Android. The file is part of the native fingerprint, and the build stops with "Runtime version mismatch" when only EAS has it.

The Android `preview` and `production` builds compile only the two ARM architectures. The default EAS machine has 16 GB of memory, and Gradle stopped there with four architectures in parallel. The `preview` build uses two Gradle workers. The `production` build uses one worker and runs `:app:mergeReleaseNativeLibs` before `:app:bundleRelease`. The bundle task alone runs R8 first, and the Skia build then has too little memory. Keep this order. An Android emulator on an Intel computer needs the `e2e` profile. Google Play does not offer the app to devices that run only Intel code, such as some Chromebooks.

A build without its RevenueCat key shows "Can't load plans. Try again." on the paywall. Never use a `test_` key: the SDK rejects it in a release build, and Compozy Cloud does not accept its purchases.

Git ignores the generated messages of `packages/i18n`. An EAS build makes them in its `eas-build-post-install` hook, before it bundles the app.

The **Mobile native** workflow bundles the app and compiles the Swift and Kotlin code of each pull request, without a signature. It also checks the privacy manifest of the iOS app ([declarations](store/privacy/app-store-privacy-labels.md#privacy-manifest)).

The **Mobile release** workflow makes the store builds from a commit of `main` and sends them to TestFlight or to internal testing. Use it for each store build. Do not run `eas submit` from a computer.

Remote updates are off in every variant (`updates.enabled` in `app.config.ts`). The app runs only the JavaScript of its build, so each fix needs a new store build. Do not run `eas update`: no build reads its result. To turn updates on again, first add a code signature of our own (`updates.codeSigningCertificate`).

The runtime version of a build is its native fingerprint. The **Mobile (native fingerprint)** check reports whether a pull request changes the native code. `bun run fingerprint` prints the fingerprint locally.

## Links

A link from outside the app never selects a screen by its path (`src/app/+native-intent.ts`). A link that launches the app shows the first screen, and a link to the open app changes nothing. The app reads only these links:

| Link                                                      | Comes from                                    |
| --------------------------------------------------------- | --------------------------------------------- |
| `https://app.compozy.com/auth/callback`                   | The browser, at the end of a sign-in          |
| `compozy://notification?…`                                | A notification on Android. It holds only IDs. |
| `<scheme>://e2e/clock-skew`, `<scheme>://e2e/push-target` | The flows in `.maestro/`, in the `e2e` build  |
| `compozy-dev://expo-development-client/?url=…`            | Metro, in the development build               |

To add a link, read it in a service of `src/platform/` and check each field. Never show its text.

The [phone app release runbook](../docs/runbooks/mobile-release.md) holds the release steps. `store/README.md` holds the store text, the answers, and the checks before a submission.

## Store compatibility

Set the store release version in `app.config.ts`. The native bridge reads the installed version from the iOS bundle or Android package.
The cloud can request an update on enrollment or computer access. See the [mobile staging runbook](../docs/runbooks/cloud/mobile-e2e-staging.md#mobile-compatibility-and-push-rollout).
