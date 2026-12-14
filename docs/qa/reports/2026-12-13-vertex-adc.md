# Vertex AI inference through native ACP providers

**2026-12-13 · Targeted QA · Dora · [J-22](../journeys/J-22-provider-settings-canary.md) · [MS-vertex-provider-backend](../scenarios/MS-vertex-provider-backend.md)**

The operator registered a fresh workspace and two named provider routes on a clean macOS arm64 build
of `20478f564`. Both used global Vertex AI routing, isolated provider homes and a temporary Google
Application Default Credentials (ADC) file supplied by reference.

| Native client | Requested and recorded model | Response | Finish | Result |
| --- | --- | --- | --- | --- |
| Claude ACP bridge v0.117.1 | `claude-sonnet-5-5` | `COMPASS-555` | `end_turn` | Pass |
| Gemini CLI v0.73.0 | `gemini-3.5-flash-lite` | `COMPASS-555` | `end_turn` | Fixed |

## Evidence

Through `compozy session prompt`, the operator asked each model to uppercase the word
“compass” and append the sum of 348 and 207 after a hyphen. The streamed responses
matched independent reads of `compozy session history`. Both turns reported output tokens.
Separate HTTPS CONNECT listeners observed connections to `aiplatform.googleapis.com` during
each turn. TLS remained end to end.

Before authentication, both routes refused the prompt with `provider_credential_unresolved`.
After login, Gemini initially rejected the advertised model during startup.
[BUG-20261213-gemini-vertex-model-start](../bugs/BUG-20261213-gemini-vertex-model-start.md)
records the fix. Eight focused ACP tests passed with the race detector, and the corrected
Gemini route passed the live retry. The targeted evidence audit passed and teardown reported
zero surviving lab processes.

## Scope

Both ADC inference paths passed. Express Mode requires a separate key. Web UI, invoice
reconciliation and the effective cache lifetime were outside this run.
