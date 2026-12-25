---
id: BR-browser-isolate-accounts
area: BR
title: Share browser accounts across projects within one CompozyOS profile
persona: Vera
journey: J-integrated-browser
expected: Projects and User share the account only within one CompozyOS profile and computer until the operator clears it.
entry_points: Settings → Browser; Browser profile selector
qa_status: pending
bug_ids: BUG-20261219-browser-repeat-clear
fix_status: fixed
retest_status: pass
fix_commits: d2261b1a0
evidence: evidence/2026-12-19-integrated-browser/lastagaincheck.json;evidence/2026-12-19-integrated-browser/browser-private-history.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps: BR-browser-import-chrome-logins
---

Integrated Browser · S5 · US-005 · E2E-004

1. Create a named browser profile and sign in to the fixture.
2. Switch CompozyOS profiles in the same workspace. Confirm the fixture requests login.
3. Return to the original profile and change workspaces. Confirm the account remains available in that browser profile.
4. Open an incognito tab. Confirm screenshot saves and journal exports return `browser_incognito_persistence_denied`.
5. Close the incognito tab. Check that its URL appears in neither recent URLs nor the journal.
6. Open two tabs in the named profile and one in another profile.
7. Preview **Clear cookies and cache**. Expect two affected tabs. Cancel and confirm all three tabs remain open.
8. Start a login request. Check the blocker in the preview. Complete the request.
9. Confirm the clear operation. Verify logout and two closed tabs. Check the other profile still has its account.
10. Disconnect the desktop. Sign in again and clear the same headless profile before the desktop acknowledges the first purge.
11. Confirm a new headless tab shows Guest. Check that the desktop partition remains unavailable until acknowledgment.

12. Force a desktop purge failure. Verify the partial result and the number of closed tabs.
13. Restore a profile with a dormant tab that has no window. Verify the preview counts it. Cancel the operation.
14. Connect to a computer without preview support. Verify the update message, disabled **Clear data** button and unchanged cookies.
15. Inspect the preview request. Verify one `GET` to `/browser-profiles/{id}/clear-preview` and no `POST` before confirmation.
16. Open a headless page that embeds a page of another site. Check the arguments of the Chromium process for `--site-per-process`.
    Read a snapshot, click a button in the embedded page and copy text from it. Change the appearance of the tab to Dark.
    Expect the embedded page to follow the appearance. Record the memory of the Chromium processes with 5 such tabs.

## Keep agent accounts separate

Use disposable CompozyOS profiles and synthetic accounts. Omit `runtime` and `browser_profile` for agent opens unless a step specifies them.

1. On a fresh installation without the desktop app, have an agent open the fixture. Verify `default` and `headless`.
2. Connect the local desktop app in another fresh CompozyOS profile. Sign in to the fixture in **Default** as the operator.
3. Have two agents open that URL concurrently. Verify both pages show Guest and use headless Chromium.
   List profiles with `compozy browser profiles list`. Expect one **Agents** entry with ID `compozy_agents`.
4. Have the first agent call `compozy__browser_request_login`. Select **Open tab** and use a different fixture account.
   Select **Done signing in**. Reload the second agent's page. Check the agent account there and the original account in **Default**.
5. Quit the app. Open the fixture in another project as an agent. Verify the same agent account and `compozy_agents`.
   Repeat in User. Restart the daemon and repeat. Verify that another CompozyOS profile has neither account.
6. Reconnect the app. In the original project, have the agent open the same URL with `reuse_existing: true`.
   Verify it reuses an **Agents** tab. Open a child page from that tab. Verify the child uses `compozy_agents`.
7. Create 23 named profiles in addition to **Agents**. Verify **Settings → Browser** shows 23 / 24.
   Create the last named profile and check the limit. Have an agent specify its ID in `browser_profile`.
   Verify Guest and the named profile ID on the page and its child.
8. Select **Clear cookies and cache** for **Agents**. Compare the preview count with its open tabs. Select **Clear data**.
   Verify those tabs close across projects and User. Open the fixture again as an agent.
   Verify Guest and the operator's unchanged account.
9. Delete **Agents**. Verify the profile disappears. Keep the desktop app connected and open the fixture as an agent.
   Verify **Agents** returns with no sign-in. Check that the count of named profiles remains 24.

## Keep imported logins in their CompozyOS profile

Use a synthetic Chrome folder and fixture sites. Follow the safety rules of **BR-browser-import-chrome-logins**.

1. Import all sites in one CompozyOS profile. Open an imported site in two projects and User. Verify the same account.
2. Open the site in another CompozyOS profile. Verify Guest. Verify that Settings there shows no import.
3. Open the site in a named browser profile and in an Incognito tab. Verify Guest in both.
4. Select **Clear cookies and cache** for **Agents**. Verify Guest there and the imported account in **Default**.
   Verify that **Keep in sync** is off. Change the login in the folder and verify that **Agents** stays Guest.
5. Import again. Verify the account in **Agents**.
6. Delete the CompozyOS profile. Create one with the same name. Verify that it has no import and no imported login.

## Profile and All Projects coverage

- Upgrade two workspaces with the same slug, different names and different synthetic accounts. Expect the latest name and empty jars.
- Restart twice. Confirm one purge per old partition. Verify the old grants and headless data disappear.
- Remove a project. Open the same profile under User and confirm the account and recent addresses remain.
- Migrate 25 distinct names. Confirm all remain available. Verify the creation limit applies until fewer than 24 remain.

## Previous evidence

2026-12-19 · Local scope. A workspace, an OS profile and an incognito tab each retained isolation. Repeated clearing removed the account without a desktop.
