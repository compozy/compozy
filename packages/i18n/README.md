# Localize a feature

Implement each human-facing change in every locale in the same commit or PR.
See [the locale registry](src/locale-registry.json) for the supported codes and language names.
English is the base language. Brazilian Portuguese uses `pt-BR`.

## Author messages

1. Choose the smallest existing feature domain in `packages/i18n/messages/`.
2. Add a flat JSON entry to each `<domain>/<locale>.json` file.
3. Use the same lowercase `<domain>_<meaning>` key in every language. Use ASCII letters, digits and underscores.
4. Give each input a name such as `{language}`. Translators can reorder or repeat inputs.
5. Generate the JS and declarations with `bun run i18n` from the repository root. Keep generated files out of Git.
6. Import the domain directly. Pass the selected locale to each render expression.

```tsx
import { localeNames } from "@compozy/i18n";
import { useLocale, useLocalePreference } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/runtime_language";

function LanguageLabel() {
  const locale = useLocale();
  const preference = useLocalePreference();
  const language =
    preference === "system" ? m.runtime_language_system({}, { locale }) : localeNames[preference];
  return m.runtime_language_selected({ language }, { locale });
}
```

Use `m.runtime_language_system({}, { locale })` for a message without inputs.
React Compiler can cache a call that has no locale dependency.
Include the locale in derived labels, search indexes, memo dependencies and formatter caches.
A module constant can retain the initial language for the lifetime of the application.
Pass the locale to helpers and use a function for translated module data.
CI Preflight checks message options, device reads during render, and module-level lookups across Web, Desktop, UI, Site and the React SDK.
For migrations, run `node scripts/codemod/thread-locale.mjs` to preview changes. Add `--write` to apply them.
Review the remaining calls by area in `.tmp/thread-locale.md`.

- Translate buttons, labels, tooltips, placeholders, dialogs, notifications, empty states, titles, accessible names and recovery instructions.
- Select complete sentences with `Intl.PluralRules(locale)`. Format values with `Intl.NumberFormat(locale)` and `Intl.DateTimeFormat(locale)`.
- Preserve user data, provider responses, agent instructions, code, paths, identifiers, logs and machine-readable output.
- Map known error codes at the presentation boundary. Preserve unknown details. Keep identifiers stable when translated search labels change.
- Use the owning format for site content, native surfaces and CLI help. Preserve public routes, flags and protocol values.

## Use one term for one concept

[The term list](terms.json) has the name of each concept in every language. [The glossary](../../docs/_memory/glossary.md) defines the concepts.
Read the list before you translate a message. Use the same term in documentation, on the phone and in the bundled extensions.

The generator and Preflight compare each message with the list. A run reports all the wrong messages at one time.
They also reject a space before a comma, a colon, a semicolon or the last period, because a joined fragment leaves that space.

| Field    | Use                                                                                        |
| -------- | ------------------------------------------------------------------------------------------ |
| `name`   | The term in each language.                                                                 |
| `exact`  | An English message that is only the term must use exactly the term in the other languages. |
| `when`   | The rule applies only to a message whose English text has one of these words.              |
| `unless` | The rule ignores a message whose English text has one of these words.                      |
| `avoid`  | The words that a message must not use for this concept, for each language.                 |
| `allow`  | The keys that keep an avoided word or a different form of the term, for each language.     |

End a word or a key with `*` to match each longer one. A word matches in uppercase and lowercase.
Add a key to `allow` only when the message quotes a command, a setting or an external name, or when the grammar needs a different form.
When two translations of one concept appear, choose one, correct the messages and add the other to `avoid` in the same change.

## Give each daemon error a sentence

A failed request of the daemon has a stable code and a cause in English. `web/src/lib/daemon-error-message.ts` replaces the known codes with a sentence of the `daemon_errors` domain.
Preflight reads the error codes in `internal/` with `scripts/daemon-codes.ts`. It rejects a code without a sentence and names the code, its Go line and the catalog to change.

When you add an error code in Go:

1. Add `daemon_errors_<code>` to `messages/daemon_errors/en.json` and `messages/daemon_errors/pt-BR.json`. Write a complete sentence without inputs. Tell the user what to do next when an action can help.
2. When the cause has facts that the sentence does not have, such as a path or a field, add the key to `causeCodes` in `web/src/lib/daemon-error-message.ts`. The web app then shows the cause as details.
3. Use `codesWithoutSentence` in `scripts/daemon-codes.ts` only for a code that no person reads, and write the reason above it. The check also rejects an entry that has a sentence now or that is no longer in the Go source.

An unknown code keeps the text of the daemon.

## Select the language

The application calls `installLocaleRuntime` once in `web/src/main.tsx`.
The `system` preference follows the first supported browser language. An unmatched list uses the base locale.
An explicit choice uses device storage under `compozy.locale`. The desktop bridge restores that preference across daemon ports.
A newer local selection supersedes a delayed desktop response.
A storage failure keeps the selection in memory.

An app without a DOM calls `installLocaleDevice` before its first render. It gives its own storage, system languages and change event.

Use `setLocalePreference` to change the device preference.
Use `subscribeLocale` outside React when a view must respond to preference or system changes.
Use `getLocale()` in device event handlers. Pass an explicit locale for server requests, site routes and native menus.
For a site route, wrap shared controls in `<LocaleProvider locale={locale}>` from `@compozy/i18n/react`.
Inside that tree, `useLocale()` follows the route during server rendering, hydration and navigation.
Pass the route locale explicitly to messages and formatters outside React. `getLocale()` reads the device preference.

Never change global state for a server request. The interface language does not control agent responses.

Preserve the React tree, active sessions, focus and drafts during a switch.
Do not change route keys or reload windows. Never translate DOM text or stored data.

To add a locale, add its tag and self-name to `names` in `src/locale-registry.json`.
Supply each domain file and corresponding content for every affected surface.
Language-only matches use the base locale first, then the other tags in lexical order.

Use `native_*` domains for server-rendered Go content. Go embeds those catalogs and the locale registry directly.
The Go build requires no JavaScript generation. Do not import native domains in the browser.

Bundled extensions embed their own `extensions/<extension>/messages/<domain>/<locale>.json` files.
Use the same domain prefixes, named inputs and terms. Preflight validates every extension catalog, including extension-only changes.
Keep the SDK independent of daemon packages and the source checkout.

## Generation and caching

Paraglide compiles each client pattern through `compilePattern`. It uses local dependencies without remote plugins or a project database.
Each client domain emits one tree-shakable JS module, one declaration file and one digest.
The digest covers the locale sources, term list, generator, registry, pinned compiler dependency and both outputs.
The generator validates changes before publication and preserves unchanged files.
It removes obsolete domain files. Vite observes catalog edits and regenerates the affected modules.

Turbo caches `@compozy/i18n#build` and restores `generated/**` before consumers run.
Direct workspace commands also prepare their inputs. The compiler stays outside the client bundle.

## Review the evidence

Use the CI results for the current head. Agents run no local checks.

1. Exercise the changed flow in the owning suite in every supported locale.
2. Test a live switch with active state. Include the accessible name and an error or empty state when applicable.
3. Review `i18n-copy-inventory` for new literal text. Check dynamic text and non-JSX surfaces separately.
4. Check catalog generation, consumer type checks and every affected journey. Inspect the screenshots for clipping and incorrect language.

The lint lane compares changed source files with the first parent of the tested commit.
It rejects new JSX text, accessible names, placeholders, notification text and static navigation labels.
In React Native source, it also rejects literal text in `accessibilityLabel`, `accessibilityHint`, screen options and `Alert`.
Routine PRs scan only changed sources. Full CI, main and changes to the guard also record every existing candidate.
For a required literal identifier, place `/* i18n-keep: reason */` immediately before the expression. State the contract that requires it.
Never exempt translatable copy.

Delete a message when you remove its last caller.
Preflight compares message keys and production references with the first parent of the tested commit.
It rejects a new unused key and a retained key that lost its last caller.
The `i18n-copy-inventory` artifact contains `i18n-usage.json`. Review the `unused` list and the separate `computed` candidates for dynamic lookups.
The scan covers Web, Mobile, Desktop, shared packages, the React SDK, Go and bundled extensions.
Tests, stories and generated code do not count as callers.
The web lane validates keys, placeholders, terms, generated exports and interpolated values.
It expands base messages for pseudo-localization and renders an expanded runtime domain in an isolated directory.
The `i18n-measurements` artifact records cold generation, a warm repeat, a single-domain edit and the production bundle.
The cold summary separates catalog reads and validation, compiler import, compilation and publication.
Catalog bytes include all locale files. Compiled bytes include JavaScript and declarations for recompiled domains.
Turbo displays generation logs only for cache misses. A warm generator run skips the compiler import.
Expect zero recompilations on a warm repeat and one after that edit.
Compare module counts, startup bytes and gzip bytes with the previous build on the same runner class.
The gzip measurement uses level 1. The client graph permits at most one generated module per domain.

For performance comparisons, the `ci:full` label selects the existing performance lane.
It records five samples per language without retries. Each sample starts with a fresh browser context and then repeats the navigation.
Compare the medians for first contentful paint, rail visibility, JS transfers, long tasks and the first translated frame.
The `e2e-perf-census` artifact retains the samples. The desktop switching budget remains separate.

## Shell messages

Use a small `_core` domain for new shell labels and fallback errors.
The web build also extracts the shared functions from large feature catalogs.
The compiler keeps one definition for each key and both translations together.
The routes, adapters, skeletons and shell modules in `scripts/shell-catalogs.ts` select the shared keys.
A shell module outside that list loads the full domain with the shell. Add the module to the list, or move the code that only one screen needs to its own module.
Keep the feature import when a label already exists there.
Inspect `web/.artifacts/i18n-bundle.json` for the entry and application route sizes.
