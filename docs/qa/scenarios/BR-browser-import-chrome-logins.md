---
id: BR-browser-import-chrome-logins
area: BR
title: Import Chrome or Dia logins, keep them in sync and remove them
persona: Dora
journey: J-integrated-browser
expected: One import gives Default and Agents the chosen logins. Accounts in use stay, the sync never opens a macOS prompt, and a removal takes every imported login back.
entry_points: Browser start view; Settings → Browser → Profiles and sign-ins → Browser logins; compozy browser logins
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-resolve-login; BR-browser-isolate-accounts
---

Browser login import · US-001 to US-003 · US-005 to US-007 · E2E-001 to E2E-003 · issue #2561

## Safety

- Use a synthetic Chrome folder, synthetic cookies and fixture sites. Point `COMPOZY_BROWSER_CHROME_USER_DATA_DIR` at that folder.
- For the steps with Dia, point `COMPOZY_BROWSER_DIA_USER_DATA_DIR` at a second synthetic folder.
- Never read a personal Chrome or Dia profile. Never open a keychain prompt on a shared Mac.
- Use a daemon with a synthetic key for every step outside **Check the macOS prompt**.
- Only the operator walks **Check the macOS prompt**, with a signed build and a disposable macOS account.
- Keep cookie values, site names and browser profile names out of the evidence.

## Import all sites

1. Open **Browser** with no earlier import. Check **Stay signed in to your sites** on the start view.
   Before any click, check the destinations, the sentence about agents and the sentence about accounts in use.
2. Sign in to one fixture site in **Agents** with a different account.
3. Select **Import from Chrome**. With two Chrome profiles, check that a selector appears before the import starts.
   Check that the last used Chrome profile is the default.
4. Verify the number of imported sites. Verify that one site kept its account.
5. Open an imported site in **Default** and in **Agents**. Expect the synthetic Chrome account in both.
   Open the site of step 2 in **Agents**. Expect the account of step 2.
6. Open the start view again. Verify that the card does not return. Repeat on a new CompozyOS profile with **Not now**.
   Verify that **Settings → Browser** keeps **Import from Chrome**.
7. Repeat with no open page. Verify that **Settings** names each waiting destination.
   Restart the daemon, then open an imported site. Verify the account on the first load.
8. Select the import twice. Expect one import. Start a different import during it and expect the busy message.

## Choose sites

1. Select **Choose sites**. Verify that every site is selected. Search for one site.
   Search for a site that is not in the list. Verify that the dialog keeps its height.
2. Clear every site. Verify that the import action stays in place and is disabled.
3. Select all sites except one, then import. Verify that the cleared site asks for a sign-in in both destinations.
4. Stay in **Settings** and select **Choose sites** again. Verify that the list loads again and that the import waits for it.
   Verify that the dialog shows the shape of the list, **Keep in sync** and **Cancel** while it loads.
   Verify that the site of step 3 is still cleared.
5. Sign in to a chosen site with a different account and import it again. Verify that the Chrome account replaces it.
6. Add a new site to the synthetic Chrome folder. Verify that the sync does not add it.
7. Repeat with at least 2,000 sites. Verify that the list scrolls and the search responds without a delay.

## Choose the source browser

1. Start the daemon with the Chrome folder only. Open the start view. Verify **Import from Chrome** and no list of browsers.
   Repeat with the Dia folder only. Verify **Import from Dia**.
2. Start the daemon with both folders and no import. Verify a list with **Chrome** and **Dia**, and that Chrome is the default.
   Verify that a screen reader reads its name as "Source browser".
3. Choose **Dia**. Verify that the action, the consent text and the macOS notice name Dia. Import.
   Verify the Dia account in **Default** and in **Agents**.
4. Open **Settings → Browser**. Verify that **Browser logins** shows Dia and its profile. Change a login in each folder.
   Verify that the sync copies only the change from Dia.
5. Use the same profile ID in both folders. Import from Dia, then select **Choose sites** and choose **Chrome**.
   Verify the list of Chrome. Import one site. Verify that the sync now follows Chrome and only that site.
   Verify that the sites from Dia stay and no longer change. Verify the notice about a different source.
6. With an import from Dia, have an agent request a sign-in. Verify **Import from Dia** on the card and no list of browsers.
7. Remove the Dia folder. Verify the paused state with the name of the Dia profile. Verify that the imported logins stay.
8. Repeat steps 2 to 4 in Brazilian Portuguese.
9. Use a Dia folder with three or more profiles. Set `profile.profiles_order` in its `Local State` to an order that is not
   alphabetical, with the last used profile not first. Select **Choose sites** and choose **Dia**.
   Verify that the profiles have that order, that the last used profile is selected, and that a text says that Dia can show
   a different name. Choose **Chrome**. Verify that its last used profile is first and that the text is not there.

## Keep in sync

1. Import all sites with **Keep in sync** selected. Change one login in the synthetic Chrome folder.
   Verify the change in both destinations within two minutes.
2. Add a site to the folder. Verify that the sync adds it.
3. Delete a login from the folder. Verify that both destinations keep it.
4. Stop CompozyOS, change a login and start CompozyOS. Verify the change without an action.
5. Clear **Keep in sync** in Settings, then change a login. Verify that nothing changes in CompozyOS.
   Run `compozy browser logins status`. Compare the state with Settings.
6. Turn the sync on. Sign out of an imported site in **Agents**. Wait for two checks, then restart the daemon.
   Verify that the site stays signed out. Change its login in the folder. Verify that the login returns.
7. Import one site into a named profile from its sign-in request. Change this site and a different site in the folder.
   Verify that the named profile receives only the change of its own site.
8. Import from a different Chrome profile. Change the same site in each Chrome profile. Verify that the named profile keeps its login.
9. Select **Clear cookies and cache** for **Agents**. Verify that **Keep in sync** turns off and that no login returns there.

## Review each paused state

1. Refuse the synthetic key. Verify the reason and **Allow sync** in Settings. Run `compozy browser logins sync on`.
   Expect `browser_login_import_needs_app`.
2. Lock the synthetic keychain. Verify that a headless page opens without the imported logins.
   Unlock it. Verify that the sync continues and the logins return.
3. Delete the synthetic key of the imported logins. Verify the text about the reset keychain and the new import action.
4. Remove the Chrome profile from the folder. Verify the reason. Verify that the imported logins stay.
5. Use an unknown cookie format. Verify the update message and that nothing changes.
6. Make the daemon and the app unable to read the folder. Verify the text about macOS, **Open System Settings** and **Try again**.
   Repeat for an import, for **Choose sites** and for a paused sync.

## Remove the imported logins

1. Import into **Default**, **Agents** and one named profile. Use a sign-in request for the named profile.
2. Select **Remove imported logins**. Check the sentence about data outside cookies. Confirm.
3. Verify that each imported site asks for a sign-in in all three profiles. Verify that other sites keep their accounts.
4. Verify that the synthetic Chrome folder did not change.
5. Repeat with the desktop app closed. Verify that Settings and the CLI name the waiting destination.
   Open the app. Verify that the login is gone before the first page loads.
6. Remove, then import from a different Chrome profile while **Agents** is closed. Expect only the new account.
7. With a test browser that refuses to delete cookies, remove the logins while a page of **Agents** is open.
   Verify that Settings names **Agents** with **Try again**. Open a new page there. Expect `browser_login_removal_pending`.
   As an agent, expect the same code and a message that names the operator.
   Restart the daemon. Verify that Settings still names **Agents** with **Try again**.
8. Import a different site. Verify that Settings shows the waiting import and the open removal on separate lines.
   Let the browser delete cookies again, then select **Try again**. Verify that the removal ends and that the later import stays.
9. Repeat step 8 with `compozy browser logins remove --outstanding --yes`. Run it again and expect a success with no browser named.

## Check who can use the import

1. Set `browser.cookie_import_enabled = false`. Verify that every import action disappears and the sync stops.
   Verify that the imported logins stay and that a removal works.
2. As an agent, call `compozy__browser_status`. Expect only `supported` and `state` in `login_import`.
   Call the import, sync, site list and removal routes. Expect `browser_operator_only`.
3. Open CompozyOS from a phone and from a Remote Computer. Verify that no import action appears.
   Call a login route from the remote client. Expect `browser_login_import_local_only`.
4. Start an import from the CLI identity through HTTP. Expect `browser_login_import_needs_app`.
5. Set `browser.executable_path`. Verify the message about the custom browser path.

## Check the reports

1. Verify one notice for each import. Select it and check that **Settings → Browser** opens. Repeat in Brazilian Portuguese.
2. Select **User** in the Journal. Verify one entry for each import and each removal, with a localized label.
3. Search the logs, events, notices and Journal for a synthetic cookie name, value, site and Chrome profile name. Expect no match.

## Check the macOS prompt

The operator walks this section with a signed build.

1. Start CompozyOS, restart it and have an agent open a page. Verify that no keychain prompt opens.
2. Select **Import from Chrome**. Verify that the card explains **Always Allow** before the click.
3. Select **Deny**. Verify that nothing was imported and that **Try again** is available.
4. Select **Try again**, then **Allow**. Verify the import, the paused sync and **Allow sync** in Settings.
5. Select **Allow sync**, then **Always Allow**. Verify that the sync continues.
6. Restart the daemon. Verify that the sync continues with no prompt.
7. On a Mac with Dia, choose **Dia**. Verify that macOS asks for **Dia Safe Storage**. Select **Always Allow** and verify the import.
   Verify that the earlier answer for Chrome is still valid.

## Check the macOS folder access

The operator walks this section with a signed build on macOS 27 or later, with a disposable profile in the real Chrome folder.
Do not set `COMPOZY_BROWSER_CHROME_USER_DATA_DIR` or `COMPOZY_BROWSER_DIA_USER_DATA_DIR`, because macOS protects only the real folders.

1. Turn off Full Disk Access for `compozy` and for the terminal that starts it.
2. Turn off **Google Chrome** for **CompozyOS** in **System Settings → Privacy & Security → Files & Folders**.
   Select **Import from Chrome**. Verify the text about macOS and that nothing was imported.
3. Select **Open System Settings**. Verify that **Files & Folders** opens. Turn on **Google Chrome** for **CompozyOS**.
4. Select **Try again**. Verify the import. Change a login in Chrome and verify that the sync copies it.
5. Quit the app. Verify that the sync stays active and changes nothing. Open the app. Verify that the sync continues.
6. From an agent session, list the Chrome folder. Expect a denial.
7. Repeat steps 2 to 6 with a disposable profile in the real Dia folder. Verify that the text and **Files & Folders** name **Dia**.

## Daemon signature

1. Simulate an untrusted daemon. Verify that the app explains how to stop it and reopen the desktop app.
2. Keep that daemon and connect a protected app. Confirm the import remains unavailable.
3. Use signed arm64 and Intel release archives. Verify both against the same Developer ID requirement as the bundled daemon.
4. Confirm the existing browser and app protection checks still apply.
