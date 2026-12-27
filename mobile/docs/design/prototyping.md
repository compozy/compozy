---
target: library
host: expo
prototypes: src/prototypes
entry: "{slug}.proto.tsx"
providers: proto.canvas.tsx
dev: proto dev
preview: "proto url {slug} --bare"
evidence: "proto evidence {slug} --state <id>"
output: "docs/design/{slug}/"
---

# Prototyping

Add a state with a route to `src/prototypes/app.proto.tsx` for each screen.
Keep prototypes outside `src/app`. Proto blocks data requests in the iOS browser preview.
Use example data only. Builds and shares include fixtures.
Run `bunx proto check` from `mobile/` before review.

## Review the app

Run `bun install --frozen-lockfile` at the repository root.
From the same directory, run `bun packages/i18n/scripts/generate.ts --ensure` to generate the current translations.
In `mobile/`, run `bunx proto dev` to start the gallery with `@protohq/cli` 0.3.10.
Open **App** in the gallery. Select **Sessions by computer**, then open **Partner replay analysis**.
Select **Sign-in options** to start without an account.

The preview replaces `@/data/app-data-source` with `proto/app-data-source.ts`.
It uses the same in-memory data as Expo Go. A signed-in fixture already saw the notification offer.
The canvas loads the fonts that native builds embed. Proto supplies the phone frame and safe areas.

Use the computer ID from `src/data/fixtures.ts`. Use the workspace and session IDs from `src/data/fixture-sessions.ts`.
Keep the native data source and the Expo Router files unchanged.
