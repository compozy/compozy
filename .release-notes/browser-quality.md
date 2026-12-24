---
title: Browser pages stay sharp and usable while they move and load
type: feature
---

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
