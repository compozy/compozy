// Maestro runs this file in its own JavaScript engine: `http` and `ACTION` come from Maestro.
// It asks the host helper (sim-helper.mjs) to act on the booted simulator.
/* global http, ACTION */
const response = http.post(`http://127.0.0.1:47850/biometrics/${ACTION}`, { body: "" });
if (!response.ok) {
  throw new Error(`Simulator helper failed: HTTP ${response.status} ${response.body}`);
}
