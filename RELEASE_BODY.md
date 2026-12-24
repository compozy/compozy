## 0.8.17 - 2026-12-24

### Bug Fixes

- Build the documentation site without the Go toolchain (#2491)
- Start the live demo without a provider sign-in (#2495)
- Read the Android bridge sources as UTF-8 on EAS (#2496)
- Show an end date for complimentary Pro in the phone app (#2502)
- Open the card of a notification after Android ended the app (#2503)
- Open the queue from a group of Android notifications (#2501)
- Keep a busy browser page open and its links in the snapshot (#2507)
- Stop retrying deleted-session windows every five seconds (#2512)
- Render the browser control prototype without raw markup (#2534)
- Answer clarification questions in User-scope sessions (#2403)
- Repair the main checks that failed after the always-on placement change (#2541)
- Keep the focus in repeated browser prompts and update the page after a sign-in pop-up (#2535)
- Correct the browser defects from the manual QA walk (#2539)
- Keep the images of an open swarm message and the cursors of a session trace
- Correct the browser findings from the review and the QA walk (#2548)
- Retry the saved scroll position of a browser tab after a failed attempt
- Keep the keyboard focus on the line of a split beside a native page
- Correct the seven open browser bugs from the QA walk (#2550)
- Keep the failed page in the history when a new address opens
- Open the phone app after a purchase and show the plans after a subscription ends (#2552)

### Features

- Make the integrated terminal usable beside agents (#2505)
- Overhaul the Files app (#2504)
- Sharpen the integrated browser and complete its navigation and dialogs (#2511)
- Choose how always-on agents appear in the CompozyOS Session List (#2474)
- Search every session by what was said in it (#2509)
- Redesign the Swarm panel around the result, the open items and the run (#2510)
- Import Chrome logins into the integrated browser (#2508)
- Follow one alert through every agent that worked on it (#2506)

### Performance Improvements

- Check the bundled runtime once per desktop start (#2513)
- Apply the live transcript once per paint on the phone (#2516)
- Parse only the open block of a streaming reply on the phone (#2520)
- Stop repainting live status text on every frame (#2522)
- Highlight only the new text of a streaming code block (#2519)
- Write drafts once per pause and render only changed board cards (#2514)
- Halve the telemetry index that orders events by time (#2517)
- Poll hosted tool lists less and stop their fallback bursts (#2526)
- Start fewer Git processes for a changes summary (#2530)
- Load only the payloads that a resume or side chat can carry (#2525)
- Read Goal results and the newest usage without the full ledger (#2523)
- Release an idle agent while its terminal keeps running (#2518)
- Read message trail previews without tool output (#2515)
- Keep composer text out of the thread root (#2524)
- Label event pages from part headers and send transcripts without a copy (#2529)
- Store tool output once per session database (#2521)
- Shrink old session databases in the background (#2527)

### Refactoring

- Split the metadata step of a committed browser page
- Keep the browser login queries with the other browser queries

### Testing

- Run the push seal test before the synctest bubbles (#2494)
- Give the certificate test page the stream hub of a real page

### Release Notes

#### Features

##### Choose where always-on agents appear in the Session List

Set `shell.sessions.always_on` to `inline` (default), `strip` or `drawer` to choose how windows show
always-on agents until a window picks its own placement. Manage it with
`compozy config get|set|unset shell.sessions.always_on`, `compozy__config_set` or
`PATCH /api/settings/shell`. Other values fail with
`shell.sessions.always_on: must be inline, strip or drawer`.

`GET /api/sessions` and the session facets read accept `instance_threads=include|exclude|only`.
`exclude` removes every always-on agent's thread (its main session and the sessions nested under it)
from the page, total and facets; `only` returns just those threads. Responses echo the applied value.

##### Import your Chrome logins

- On a Mac with Google Chrome, **Browser** can import your Chrome logins. Select **Import from Chrome** on the start view. The logins go to **Default** and **Agents**, and your agents can use these accounts.
- **Keep in sync** copies later changes from Chrome. **Choose sites** limits the import. **Remove imported logins** takes the logins back from every browser profile that received them.
- When an agent requests a sign-in, you can answer with **Import from Chrome** on the request card.
- The import needs the CompozyOS desktop app and the daemon that comes with it. See [Chrome logins](https://compozy.com/docs/browser/chrome-logins) for the requirements and the limits of the protection.

## Migration notes

- `browser.cookie_import_enabled` is now `true` by default. CompozyOS reads nothing from Chrome before you start an import. An explicit `false` stays.
- On a Mac, the desktop app now encrypts its cookies. Do not go back to an earlier version of the app. An earlier version cannot read the encrypted cookies and can damage its cookie store.
- `compozy browser profiles import`, `compozy browser profiles import-sources` and their API routes are deprecated. They name the replacement and leave in v0.10.0. No release could complete an import with them.

##### Browser pages stay sharp and usable while they move and load

Streamed Browser pages are now sharp on high-density displays, also while you scroll. The picture
stays in place during a resize, and only a viewer on a slow link gets a lower quality for a time.
A slow viewer no longer slows the other viewers of the same page.

**Remote viewers now get up to 30 pictures each second.** The previous default limit was 12, so the
stream can use more network traffic. To return to that limit, edit the user `config.toml` on the
computer that runs the page. Set `max_fps = 12` under `[browser.remote]`, then run
`compozy config reload`.

You can use a page as soon as it appears. Browser no longer covers it until every image loads:

- **Slow pages.** After 10 seconds, the toolbar shows **Still loading** and **Stop**.
- **New tab.** A new tab opens immediately and shows its address, also when the server is slow.
- **New address.** An address that you enter during a load replaces the load.
- **Control.** The toolbar now shows who has control, so the page does not move when control changes.
- **Address field.** Enter opens a complete address or searches for your text. The field completes
  the name of a site that you visited. An open tab with a similar title is no longer the first choice.

Keys in a streamed page now work as on your computer. A key that you hold repeats, the numeric keypad
works, and shortcuts such as Option+Left on a Mac follow your system, also when the page runs on
Linux. A hover menu closes when the pointer leaves the page.

A page that does not load now shows the cause:

- **Local server.** Browser shows **Waiting for** and the address, then opens the page when the
  server starts. It waits for 10 minutes or until you select **Stop**.
- **Certificate.** A page with an untrusted certificate shows its fingerprint and **Trust and open**.
  On **This computer**, this replaces the message box, except in a sign-in pop-up. Your decision also
  covers images and data from the same origin. A streamed page can trust only local addresses, such
  as `localhost`. Browser asks again when the certificate changes or after you clear the browser
  profile. Agents cannot trust a certificate.
- **Blocked page.** When a Browser rule or a hook blocks a link, **Go back** returns to the page that
  had the link.

A tab now keeps up to 50 history entries and its scroll position when it sleeps or when CompozyOS
restarts. Incognito tabs do not. **Back** and **Forward** open saved addresses again. They never send
a form again.

In the desktop app, two tabs of the same site keep their own zoom. A page without a background is
white. A site can copy text, enter full screen or lock the pointer immediately after your click or
key press, without a prompt. An agent cannot cause these actions.

Questions from a page and HTTP sign-in on **This computer** now open in Browser, above the page. You
can sign in without a streamed tab, so **Open streamed** is gone. If you select **Leave** after a
link or a form, Browser can ask you to repeat your last action. It never sends a form again for you.
When you close a tab with unsaved changes, its page can now ask first. **Stay** keeps the tab.

**Reload** on a page of **This computer** now loads only that page. Before, it loaded the CompozyOS
window again. `prompt()` also works on these pages.

On both runtimes, **Reload** opens a POST result with GET. It does not send the form again.
This also applies to `compozy browser navigate --reload` and `compozy__browser_navigate` with
`reload: true`. A site that accepts only POST at that address can return an error.

The find bar, notices, agent controls and annotation marks now show above a page of **This
computer**. Before, the page covered them.

You can now see where an agent acts. A pointer with the session title shows each hover, click, drag and
scroll. **Find on page** also marks the match on a streamed page.

A new streamed tab no longer has an empty page behind its first page, so **Back** is unavailable there.

Pages of **This computer** keep more of your work:

- **Sign-ins.** Browser saves cookies before the app closes. Before, a sign-in from the last seconds
  could be lost.
- **Custom socket.** The app connects when `daemon.socket` has a custom path. If the connection fails,
  Browser shows the cause.
- **Failed pages.** The error and **Retry** stay after the CompozyOS window loads again.

While you type in the desktop app, an agent action on a page of **This computer** waits for a pause of
two seconds. Your keys stay in the app.

Agents get more precise answers. An uncaught exception or a rejected promise now appears in the
console log with its position. A covered target names the element that covers it.

## Migration notes

- **New settings.** In `[browser]` of the user `config.toml`, `stream_max_fps` sets the limit for
  viewers on this computer, from 1 to 60. The default is 30. `render_density` accepts 1 or 2. The
  default is 2. Set it to 1 to use less memory and CPU. It applies when Chromium starts next.
- **Remote limit.** An explicit `browser.remote.max_fps` stays, and it now takes effect up to 30.
  Previously, no value above 12 had an effect. Quality and width limits do not change.
- **Pixel ratio.** Streamed pages now report `devicePixelRatio` 2 and can load larger images.
- **User agent.** Pages in Browser now see a Chromium user agent without `HeadlessChrome`, CompozyOS or
  Electron. Update a page or server rule that finds Browser by one of these names.
- **Agent actions while you type.** An action on a page of **This computer** can now fail with
  `browser_operator_typing`. If `retryable` is true, try again after the pause. If not, inspect the
  page first.
- **Open a slow page.** `compozy browser open` and `compozy__browser_open` still wait for the page to
  load. If the wait reaches 30 seconds, they now return the open tab with `loading: true`. Before,
  they failed and removed the tab. The new `readiness` option sets the end of the wait, and `none`
  returns the tab before the server answers. An older remote computer refuses this option.
- **Console watches.** A `console_error` watch and the `browser.console_error` hook now also start for
  uncaught exceptions, rejected promises and browser errors. A watch can end earlier than before.
- **Key names.** A `press` action with a key name that is not in the documentation still works in
  this release and returns a `warning`. The next release refuses it.
- **Stream clients.** If you wrote a client for the Browser stream, send `page_info` in
  `display.features` and read `page_info` messages. Older clients get `navigation` messages for title
  and address changes until v0.8.18 removes them.
- **Database.** The upgrade adds one column and one table. Open tabs and browser profiles stay. An
  older release refuses the upgraded databases. Restore a complete pre-upgrade backup before you run
  an older release.

#### Highlights

##### Old session files become smaller in the background

CompozyOS now stores each long tool input or output one time in a session database. Earlier releases
often stored the same text more than one time.

**The local background process (daemon) also converts the databases of your stopped sessions.** Their
files become smaller, and the content of the sessions does not change. There is no setting, and you do not
have to do anything. A file that has little space to return keeps its size.

- **Start.** The conversion starts two minutes after the daemon is ready. It converts one database at a
  time, and the largest is first. A restart does not repeat finished sessions.
- **CPU.** The conversion uses up to 25% of one CPU core on average while old databases remain. One step can
  use a full core for a short time.
- **Disk space.** For a short time, the disk holds a second copy of one database. The conversion of a
  database needs free space of its file size plus 256 MiB. Without that space, the daemon tries again later.
- **Your work is first.** If you open a session during its conversion, the conversion stops and continues
  later. For a very large database, the session can take longer to open.

## Migration notes

- **First start.** The first start after the upgrade opens each session database one time to update it. With
  many sessions, this start can take longer than usual.
- **Earlier releases.** An earlier release refuses the upgraded databases. Restore a complete pre-upgrade
  backup before you run an earlier release.
