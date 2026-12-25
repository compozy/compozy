# BUG-20261213-gemini-vertex-model-start — Gemini refuses the first prompt for an advertised Vertex model

- **Status** verified
- **Impact** Blocks-Completion
- **Severity** High · **Priority** P1
- **Persona** Dora · **Journey** J-22
- **Scenario** MS-vertex-provider-backend
- **Found** 2026-12-13 · [Run report](../reports/2026-12-13-vertex-adc.md)

## Reproduction

1. Configure a Gemini ACP provider with Vertex AI, global routing and a valid ADC file reference.
2. Select `gemini-3.5-flash-lite` from the advertised models and submit a prompt in a fresh session.
3. Read the result and session history.

At `b66794663`, the first prompt returned `model_unavailable` even though the diagnostic listed
the requested model. Gemini CLI v0.73.0 exposed the selected model through read-only ACP state.
CompozyOS tried to write the model after session creation.

## Fix and verification

Commit `20478f564` selects the model through `GEMINI_MODEL` before launch. For a read-only
model list, the provider must explicitly report the requested ID as current. A missing or different
ID still fails negotiation. The live retry produced the expected response and an `end_turn`
event with the requested model. `TestGeminiVertexStartupModel` covers confirmation, mismatches
and missing IDs on new and resumed sessions.
