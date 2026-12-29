// Maestro runs this file in its own JavaScript engine: `http` and `CODE` come from Maestro.
// It asks the host helper (sim-helper.mjs) to confirm this phone as the first approval device of the
// test computer. CODE is the code that the phone shows.
/* global http, CODE */
const response = http.post("http://127.0.0.1:47850/passwords/confirm-phone", {
  body: JSON.stringify({ code: CODE }),
});
if (!response.ok) {
  throw new Error(`The phone was not confirmed: HTTP ${response.status} ${response.body}`);
}
