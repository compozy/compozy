---
id: ET-credential-approval-phone
area: ET
title: Approve a password request from the phone
persona: Iris
journey: J-operate-from-phone
expected: "A person sets up the phone in Settings → Password approvals and compares one code with the computer or with a device that already approves. A password request shows in Needs you and above the message field of its session, with the complete command. Each approval needs Face ID, Touch ID, or a fingerprint or face, and the passcode is not sufficient. A canceled check sends nothing. An approval for one use allows one use, and an approval for a time ends at the time shown. A revoke ends the access. Changed biometrics end the setup. A lost answer reads the result and never sends the approval again. The phone never shows a password or a code from 1Password."
entry_points: Phone app Settings → Password approvals; Needs you tab; row above the message field; push alert; compozy credential approver
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-needs-you-answers; ET-mobile-push-notifications; ET-mobile-operation-boundary; ET-credential-approval-mac
---

Preconditions:

- An iPhone on iOS 17.4 or later on a mobile network, with Face ID enrolled. Install the release
  candidate from TestFlight.
- A Mac on the release under test, linked to the same Compozy Pro account, with the hosted route on.
- A disposable profile that is connected to a test vault, with one password and one one-time code.
  Keep values, codes and tokens out of the evidence. Record only outcomes, IDs and error codes.
- An agent that can ask for a field with `compozy__credential_request`.

## Set up the iPhone (QA-001)

1. Open **Settings → Password approvals** before 1Password is connected. Check that the row says to
   connect 1Password on the computer first, and that its switch is off and disabled.
2. Connect the test vault. Turn on the switch and cancel Face ID. Check that no code shows and that
   `compozy credential approver list` has no new device.
3. Turn on the switch again and pass Face ID. Compare the code with **Vault → 1Password** on the Mac.
   Confirm it there. The phone says **This phone can approve.** within 5 seconds.
4. Set up a second device. The code shows in **Needs you** and in **Password approvals** on the
   iPhone. Compare it with the other device, select **Codes match**, and pass Face ID.
5. Start another setup on the second device and select **Not my device** on the iPhone. The other
   device says that the setup was refused.

## Answer from the iPhone

1. Lock the screen of the Mac. Ask the agent to use the one-time code in a command. The push arrives
   on the locked iPhone. Tap it. The request opens after app lock.
2. Compare the item, the field, the destination, the complete command, its folder, the computer and
   the purpose with the request of the agent. Use a command, a variable and a prompt text that
   are wider than the screen. All their text wraps in the card, and nothing scrolls sideways. Copy the
   command with its button.
3. Select **Approve** and cancel Face ID. Nothing is approved, and the buttons work again. Fail Face
   ID until the system locks it. The card says how to unlock it. The passcode does not approve.
4. Approve with **Once**. The session continues and the command gets the value. Ask for the same
   field again. A new request shows.
5. Approve with **4 hours**. Check the note about the session and the end time. Run two commands.
   No new request shows. **Active access** shows the item, the session, two uses and the time left.
6. Select **Revoke**. The access leaves the list. The next command of the agent needs a new request.
7. Open a session with two requests, one from a subagent. The row says how many wait. It stays above
   the message field, and you can send a message. **Review** shows the list. Deny one. The other stays.
8. Leave a request open for 30 minutes. One reminder arrives and opens the same card.
9. Approve one request on the Mac while the card is open on the iPhone. The card says where it was
   approved. Repeat, but approve on the Mac while Face ID shows on the iPhone, then cancel Face ID. The
   card still shows the result of the Mac. Then delete the session of an open request while its
   notification card shows. The card says that the request is no longer open.
10. Turn on airplane mode directly after Face ID passes. The card says that it checks the result.
    Turn the network on. The result shows without a tap, and the history on the Mac has one approval.
11. Turn off the network before you select **Approve**. The card says that the computer is offline and
    that nothing was approved.
    Then set `credentials.max_grant` to `"0"` on the Mac while a request waits
    and **4 hours** is selected. The card offers only **Once**, and **Once** is selected.
12. Set the clock of the iPhone 10 minutes ahead and approve. The card asks you to correct the clock.
13. Add an alternate appearance to Face ID. The card and **Password approvals** ask for a new setup.
    **Approve** does not show, and **Deny** works. Set the phone up again.
14. Turn off the last approval device. The question names the 1Password token. Sign out on another
    phone that approves. It leaves the device list of the Mac.
15. Change the app to Brazilian Portuguese. Repeat one setup and one approval with VoiceOver.
16. Connect to a computer with an older version of CompozyOS. **Password approvals** has one disabled
    row, **Update CompozyOS on {computer}**. No request and no row shows for that computer. Update the
    computer. The row becomes active without a new start of the app. Then install the older version
    again while a request shows. The request leaves **Needs you**, its session and the badge.
17. On the Mac, select **Run again** on an ended agent terminal whose command has a 1Password reference
    without access. The card on the iPhone says **You clicked Run again for a saved command.** It has no
    **The agent says** label. A request of the agent still has the label and the quoted purpose.

## Android section (QA-002)

Use an Android phone on API 26 or later with a class 3 fingerprint. Install from Play internal testing.

1. Repeat the setup and one approval for one use and one for 4 hours with the fingerprint.
2. Check that the system prompt has no option for the PIN, the pattern or the password.
3. Add a fingerprint. The phone asks for a new setup, and the old key approves nothing.
4. Remove all fingerprints. The app says how to add one.
5. Repeat on one phone with StrongBox and on one phone with only a trusted environment. Record the
   model and which one it has.
6. Put the app in the background while the fingerprint prompt shows. Nothing is approved, and the card
   is ready again.

QA impact 2026-12-26: authored by slice S5 of the 1Password approvals. Not walked. The walk needs real
phones, a real 1Password test vault, the production cloud with APNs and FCM, and signed store builds.
The Maestro flow E2E-013 covers one setup and one approval with the software key of the simulator. It
does not prove the biometric rule.
