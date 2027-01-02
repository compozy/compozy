---
id: ET-mobile-transcript-prompt-stop
area: ET
title: Follow a live transcript, send prompts and images, and stop a turn from the phone
persona: Iris
journey: J-operate-from-phone
expected: "A running session streams messages, tool calls, and plans live and catches up after background without gaps or duplicates. A prompt starts a turn, waits above the field during a turn, and a retry after a network failure never creates two prompts. A prompt or a photo that the user sends just before the app leaves the screen still arrives. A long press on Send offers Queue, Steer, and Interrupt. A queued message offers Edit, Steer now, and Remove. The runtime sheet changes the provider, model, effort, and speed of the next message. An attached photo reaches the agent as a JPEG without EXIF and the transcript shows its thumbnail. Non-image files return `attachment_type_not_allowed_for_device_kind`. Stop confirms and stops the turn, and is absent on an idle session. The title opens the session details, which show only the facts the computer sent. The header menu and the details run the same session actions as the list. After an archive or a delete the screen closes with no error."
entry_points: Phone app transcript; composer; attach (camera, photo picker); Stop; session header and its menu; session details; session changes
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-session-attachment-picker; ET-session-attachment-unsupported-type; ET-mobile-operation-boundary
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-004, E2E-012, US-013–US-015, Decision D8):

1. Fresh install, sign in, open **Sessions**, open a session, send "continue". The agent's reply
   streams in (E2E-012 first-build outcome).
2. Open a running session. Messages, tool calls, and plans stream. Scroll up: **Jump to latest**
   shows. Older turns load page by page.
3. Background the app for 10 minutes while the turn runs. Return. The transcript catches up from
   the last event with no gap and no duplicate.
4. Drop the network mid-stream. "Reconnecting…" shows and events resume from the last sequence.
5. Send a prompt during a running turn. It shows above the field, and "1 queued" shows, until the
   turn ends. A tap on "1 queued" folds and opens the list.
6. Send a prompt with the network off. "Not sent. Retry." shows. Turn the network on and retry.
   `compozy session history <session>` on the computer shows one prompt.
7. Attach a photo with location data from the photo picker and send "what is this?". The user
   message shows the thumbnail. On the computer, save
   `GET /api/workspaces/{ws}/sessions/{id}/attachments/{attachment_id}/bytes` to a file and run
   `exiftool` on it. It is a JPEG with no GPS or camera data. Repeat with the camera; deny the
   camera permission once and confirm "Allow camera access in Settings."
8. On the computer, run
   `compozy config set session.attachments.max_file_bytes 10000 --scope workspace --workspace <workspace>`.
   Then run `compozy daemon restart`, because this key needs a restart. Attach a photo: "This image
   is too large." and nothing is sent. Set the key to `10485760` and restart again.
9. Tap **Stop**, confirm in the native alert. The turn stops and the transcript shows it. On an idle
   session, **Stop** is absent.
10. Delete the session on the computer while it is open on the phone: "This session no longer
    exists." with a back action. Move a session to another computer: "This session moved to
    {computer}."
11. A tool output above the display limit shows truncated with **Show full output** and the number of
    lines. A tap shows the rest.
12. During a turn, type a prompt, then touch and hold **Send**. Choose **Steer**, and repeat with
    **Interrupt**. The line above the field reports each result. The desktop shows the same result.
13. Type a draft. Queue a message, open its menu, and select **Edit**. The queued text is in the
    field. Change it and save. The queue on the desktop has the new text, and the draft is back in
    the field. Select **Steer now** for one message and **Remove** for another one.
14. Start an edit and let the agent take that message. Save. "Not saved · this message already left
    the queue" shows, and the text stays in the field.
15. Type a draft, close the app, and open the session again. The text is in the field.
16. Type `/`. The commands of the agent show. A tap writes the command.
17. Tap the model below the field. Change the model, the effort, and **Fast**, then save. The chip and
    the desktop show the selection. The next message uses it. Change the model
    again and save, then select **Use the last runtime** before you send a message. The chip shows
    the runtime of the last message.
18. Open the runtime sheet, change the model on the desktop, then save on the phone. "The runtime
    changed on the computer. This is its selection now." shows with the selection of the desktop.
    In an empty session, interrupt the connection after the computer receives a runtime change.
    Reconnect and compare the runtime on both devices before you send the first message.
19. Turn the network off with a session open. The model is not a button, and queued messages have no
    menu.
20. Tap the title. The details show the model, project, branch, pull request, labels, context, usage,
    and child sessions that the desktop shows for the same session. A fact that the computer does not
    have has no row, and no row shows a false zero. Copy the branch name and paste it. Tap **Model**:
    the runtime sheet of step 17 opens.
21. Open **Changes** from the details, from the header menu, and from the transcript. The files and
    the line counts agree with `compozy session changes <session>` on the computer.
22. In the header menu, pin, rename, and label the session. The desktop shows each change. Fork from
    the details and from a message. Each fork opens and names its source at the start of the
    transcript.
23. Archive the open session. The screen closes, the list shows **Undo**, and no error shows. Delete
    another open session. The app asks to confirm, and then for biometrics. The screen closes.
    Archive a session on a slow network, and open another session before the answer. The other session
    stays open.
24. Turn the computer off. The menu and the details offer no session action.
25. Let a turn with tool calls end. Its work folds behind "Worked for" and the time, and the answer
    stays in view. A tap opens the work. Open an edit call: the diff has colors, and a long one
    offers **Show full diff**.
    Compare the edited lines with the [file permission preview](ET-mobile-needs-you-answers.md).
    A single final newline ends the last line. A second newline adds one blank line.
26. Open a session that has a plan, subagents, a compaction, a move to another computer, and a
    message from another session. Each one shows as its own line, mark, or card, and not as raw text.
27. Touch and hold a message that you sent. Its actions show. An answer of the agent shows its
    actions without a touch. Copy the text and paste it, open the share sheet, and quote the text
    into the field. While a request or a queued message waits, **Fork from here** is disabled.
28. Tap an image of the transcript. It fills the screen, and a pinch enlarges it.
29. Scroll up during a turn. The transcript does not move when new messages arrive. "Jump to latest"
    shows the number of unread messages, and a tap returns to the end.
30. In **Changes**, open one file and read its diff. Change another file on the computer, then pull
    the list. The list reads again, and the open file stays open. Change a file again, put the app in
    the background, and return: the list reads again. A sensitive file shows no content.
31. Open **Changes** for a session in a folder without Git: "This folder isn't a git repository".
    With the list open, turn the network off and pull. The files stay, and "Couldn't refresh"
    shows with **Retry**. Turn the network on and select **Retry**. The list reads again.
32. Open a finished turn, then change the language to Portuguese in **Settings** and return. The
    session, the open turn, and the scroll position stay. The fold line, the tool calls, the
    receipts, and **Changes** show Portuguese. Commands, paths, output, and answers do not change.
33. Turn the network off, send a prompt with a photo, and leave the session at once. Open the session
    again. The prompt shows "Not sent" with its photo. Turn the network on and retry.
    `compozy session history <session>` on the computer shows one prompt.
34. Turn the network off and send a prompt. Type another text, then end the app from the app switcher.
    Start the app and open the session. The field has the text of the prompt, then the other text.
    Send a prompt that the computer accepts, end the app, and start it again. The field is empty.
35. On the computer, let an agent take or read 30 or more screenshots in one session. Open that session
    on the phone. The transcript opens and older turns load. The same tool calls on the desktop still
    show their images.
36. Send a prompt and lock the phone at once. Wait 10 seconds without a look at the phone.
    `compozy session history <session>` on the computer shows the prompt one time. Attach a photo and
    lock the phone at once. Unlock it: the photo is ready to send, with no error and no tap. Repeat
    both on a slow cellular connection.
37. Select **Settings → About → Copy diagnostics** and paste the text into a note. It has the version of
    the app and of the system, and "Last error: none" on a fresh install. If a part of a transcript
    shows "This part can't be shown on the phone." in this walk, confirm that the other parts stay and
    that **Copy diagnostics** now names the error. If a screen shows "Something went wrong", confirm
    that the tabs stay, that **Back** leaves the screen, and that **Try again** opens it. The text never
    has a title, a prompt, an answer, a path, or a command of a session. Attach it to the report.
38. Ask the agent for an answer with a web link whose text is not its address, an email address, and a
    link to a file of the project. Touch and hold the web link: an alert shows the address with
    **Copy link** and **Open link**. A tap opens the page in the app. A tap on the email address opens
    the mail app. The file shows as code, and a tap on it does nothing.
39. Delay the network of the phone and open a session with an image in the transcript. Put the app in
    the background before the image loads, and return after one minute: the image loads without a tap.
    Do the same with a diff in **Changes**. Then open another session with an image and turn the
    network off before the image loads: **Retry** shows in its place. Turn the network on and select
    **Retry**: the image shows.
40. On the iPhone, turn on VoiceOver. Send a prompt during a turn, copy a code block, and start a
    refresh of **Changes** with the network off. VoiceOver says each status when it appears, one time.
    Repeat with TalkBack on the Android phone.
41. On the Android phone, type a draft and select the camera. While the camera shows, run
    `adb shell am kill <package>`. Take a photo and accept it. The app starts again. Open the same
    session: the draft and the photo are in the field, and the prompt arrives with the photo. End the
    app and start it again: the photo does not come back. Repeat with the photo picker.
42. Create an empty session. Type a draft and reopen the session from the list.
    Attach a photo. Open the runtime sheet, change the selection and save it.
    Check that the draft and photo remain. Send them and check the first turn on the computer.
    In another empty session, enter a slash command. Check suggestions when the computer advertises commands.
43. Send the first message with a provider that needs a login. Check the provider error and the computer name.
    Restore access on the computer. Retry the message and check for one user message in the transcript.
44. Ask an agent to message two other sessions, one of them an always-on agent, and to wait for the
    answers. The transcript shows one mark with a face for each session and the number of messages.
    The mark has the same number as the desktop. The message text does not show in the transcript.
45. Tap the mark. The messages open as one conversation at the first message of the mark. Tap a face.
    The conversation opens at the first message of that session with a ring around it. Use the
    arrows to go to the previous and the next mark. Tap the name of a session to open it.
46. Ask one agent to message a deleted session. The mark says that a message was not sent, and the
    conversation shows the reason. Pause an always-on agent and message it. The conversation says
    that the message is held until the agent resumes, also for an agent of another profile. Scroll up
    while another agent sends a message. The unread count of the transcript goes up.
47. While agents talk, let the agent ask you a question and ask for a permission. Both stay in the
    transcript and above the composer, and not behind a mark. **See the talk** opens the messages
    of that turn.
48. Open an always-on session from the list, from a notification, and from a mark. The header shows
    the name and the face of the agent and the same state as its row. The details also show the
    name of the session.
49. Open an always-on session with a proposal, a failed check, a lost wake-up, and an approval that
    expired. Each report says the same as on the desktop. A proposal that you picked or dismissed
    on the desktop says so.

50. Use an always-on agent with two schedules that always report. Open its session on the phone after the
    first report of the day. One card shows the day, the items of each schedule and **Checked at**. It
    has the same items and the same words as the desktop.
51. Keep the session open and let the next run change an item. The same card changes, with the new item
    first and **New** after its text. No second card shows, and **Jump to latest** counts no new message.
52. Close the session and open it again. The card shows the present items. A gray placeholder can show
    first, and the page does not show old items.
53. Use a day with more reports than one page. The card is at the first loaded report. Scroll up to the
    older page: the card moves to the first report of the day and does not show two times.
54. Start a new conversation for the agent in the middle of the day. Both conversations show one card
    with the same items.
55. Tap an item with a web page: the page opens in the app. Tap **2 done**: the finished items show. Make
    the last check of one schedule incomplete: the card says it, and the items of the last complete
    check stay.
56. Put the app in the background, open the card on the desktop, and return to the phone. The card
    reads again. Turn the network off: the card stays. Connect to a computer with an older release: each
    report shows its own card, as before.
57. Open the main session of an agent in another profile: it shows the day cards too.
58. Resolve the last item of a schedule and run it again: its section says "Nothing is open at the
    moment." On a day where no check found something, it says "Nothing to report so far." Exceed the
    daily limit of notices: the card lists them under **Notices without an alert**.
59. Repeat steps 50, 51, 55 and 58 in Brazilian Portuguese, with the largest text size and on the smallest
    phone. VoiceOver and TalkBack read the day as a heading, each item, and "New".

QA impact 2027-01-01: steps 50 to 59 added for the day card of an always-on agent. Not walked.

QA impact 2027-01-01: steps 44 to 49 added for the messages between agents, the header of an
always-on session, and its reports. Step 26 now names the mark. Not walked.

QA impact 2026-12-26: steps 42 and 43 cover the composer before the first turn. Not walked.

QA impact 2026-12-25: step 23 now has an archive that ends after the user left. Not walked.

QA impact 2026-12-25: steps 38 to 41 added for the address of a link, an interrupted image, the spoken
status, and a photo after Android ends the app. Not walked.

QA impact 2026-12-24: step 37 added. Before, one message that the app could not draw closed the whole
app. Unit tests own the broken part and the broken screen, because a normal session cannot make one.
Not walked.

QA impact 2026-12-24: step 36 added for a prompt and a photo that finish after the app leaves the
screen. Not walked.

QA impact 2026-12-22: step 35 added for phone reads without the bytes of tool images. Not walked.

QA impact 2026-12-22: steps 33 and 34 added for a prompt that is not sent when the user leaves. Not
walked.

QA impact 2026-12-22: step 32 added for the two languages of the transcript. Not walked.

QA impact 2026-12-21: steps 25 to 31 added for the transcript parity and the changes screen, and step
11 now names the number of lines. Not walked.

QA impact 2026-12-21: steps 12 to 19 added for the composer parity and Decision D9, and steps 20 to 24
for the session details, the header menu, and the changes. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.

### Continue after worktree removal

1. Open a stopped session after worktree removal. Check the notice above the composer before you send anything.
2. Verify the worktree name, conversation status, destination and file warning. Check that the phone starts no poll.
3. Confirm **Continue in the project folder**. Verify that the session changes folders without a message.
4. Repeat with the session already open. Remove the worktree on the computer. Send a message with an image.
5. Check the unsent message and notice. Check the details and transcript for error codes, paths and session IDs.
6. Tap the action twice during the change. Verify progress, one change and one accepted message with the original image and request key.
7. Repeat with a busy session, a different binding and an offline computer. Check each explanation and the retained message.
8. Try an older computer that refuses phone unbind. Check the instructions for **Use project root** on the computer.
9. Send two messages before the first refusal appears. Confirm once. Check one accepted copy of each message.
10. Send before session detail arrives. Confirm the missing folder. Verify one accepted copy and the original request key.
11. Change the binding after the first response. Verify that the phone keeps the new binding and the unsent message.
12. Restore the same worktree on the computer after a refusal. Check that the notice disappears and **Retry** returns.
13. Verify that the phone sends nothing until you tap **Retry**. Check that the session keeps the restored worktree.
14. Delay the second refusal until the folder change starts. Repeat with the refusal after the change ends.
15. Check one retry per refused message with the original request keys. Verify that a repeated refusal stops automatic retries.
16. Restore the folder just before confirmation. Check that **Retry** returns and the session keeps its folder.
17. Delay a session detail response that still reports the missing worktree. Confirm the unbind on the computer.
18. Release the delayed response and fail the next refresh. Check that the missing folder notice stays hidden.
19. Send a new message. Verify that it uses the project folder and not the removed worktree.
20. Restore the worktree while the notice shows. Confirm **Continue in the project folder** and fail the next refresh.
21. Check that **Retry** shows at once. Verify the message and image, no unbind and no automatic send.
22. Repeat in English and Brazilian Portuguese.

QA impact 2026-12-26 (#2595). Not walked.

QA impact 2026-12-28 (#2601): steps 17 to 21 cover a late detail response and a failed refresh. Not walked.
