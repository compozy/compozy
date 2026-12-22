// Maestro runs this file in its own JavaScript engine: `http` and `ACTION` come from Maestro.
// It asks the host helper (sim-helper.mjs) to turn the hosted route of this computer on or off.
/* global http, ACTION */
const response = http.post(`http://127.0.0.1:47850/hosted-route/${ACTION}`, { body: "" });
if (!response.ok) {
  throw new Error(`Hosted route ${ACTION} failed: HTTP ${response.status} ${response.body}`);
}
