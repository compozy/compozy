// Maestro runs this file in its own JavaScript engine: `http` and `ACTION` come from Maestro.
// It asks the host helper (sim-helper.mjs) to prepare or send a notification to the booted simulator.
/* global http, ACTION */
const response = http.post(`http://127.0.0.1:47850/push/${ACTION}`, { body: "" });
if (!response.ok) {
  throw new Error(`Push ${ACTION} failed: HTTP ${response.status} ${response.body}`);
}
