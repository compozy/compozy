---
id: BR-browser-follow-session
area: BR
title: Follow the pages of a session from its conversation
persona: Marina
journey: J-integrated-browser
expected: The conversation shows what the agents browse, returns to each page with one click, and takes the image or the text of a page into a message.
entry_points: session header, session conversation, Browser window
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-close-tab, BR-browser-resolve-login
---

Integrated Browser · US-006, US-017, US-018, US-025 · E2E-012, E2E-013

**Session header**

1. Open a session with no page. Verify that the **Browser** button shows no number.
2. Have two subagents open three pages. Verify that the button shows 3 in one second, with no window change.
3. Verify that the button names the agents that browse. Stop them and verify that the mark goes away.
4. Play sound on a page that is not on screen. Verify the sound mark. Show that page and verify that the mark goes away.
5. Stop the daemon. Verify that a dash replaces the old number on the button within 45 seconds.
   Start the daemon. Verify the correct number after the client reconnects.
6. Connect to a Remote Computer that runs the previous release. Verify that the button works and shows no number.

**Browser steps**

7. Read the steps of an agent that opens, reads and captures a page. Verify that an open says "Opened" and gives the address.
8. Select **Show tab**. Verify that the session Browser opens beside the conversation on that page.
9. Close the page. Select **Reopen**. Verify the same tab ID.
10. Close the page and wait until it cannot return. Select **Open in new tab**. Verify that the address opens in the Browser of the session.
11. Open a private page and close it. Verify that its steps have no link.
12. Select the page image of a capture. Verify the full image. Delete the artifact and verify that the step says that the image expired.
13. Set the window width to 390 px. Verify that the title stays readable and that the host does not shrink to one letter.

**Page content in a message**

14. Write a draft in the composer. Open a page in the session Browser. Select **More**, then **Add screenshot to conversation**.
15. Verify that the draft stays, that the image and the address follow it, and that nothing was sent.
16. Select text on the page. Open the page menu and select **Add to conversation**. Verify a quote with the page address after the draft.
17. Attach images until the composer reaches its limit. Repeat step 14 and verify the message of the composer.
18. Put the workspace Browser beside a session and repeat step 14. Verify that the image goes to that session.
19. Show the workspace Browser alone. Verify that the action is absent.
20. Open a private page, then a page that received a vault value. Verify that the action is absent on each page.
