# Screenshot shot list

Capture every shot from a production build signed in to review account A (see
[`review-notes.md`](review-notes.md)). Use the demo computer data only. Do not show real
projects, email addresses, or tokens. Capture each locale with the app in its language:
`en-US` in English and `pt-BR` in Portuguese (**Settings → Language**).

Use the dark appearance for all shots. Hide the status bar clutter: full battery, full signal,
time 9:41.

## Sizes

| Store       | Device class      | Size (portrait, px)      | Count  | Required                                                    |
| ----------- | ----------------- | ------------------------ | ------ | ----------------------------------------------------------- |
| App Store   | iPhone 6.3"       | 1206 × 2622              | 7      | Yes                                                         |
| App Store   | iPhone 6.9"       | 1320 × 2868              | 7      | Optional. Without it, the 6.3" set scales up.               |
| Google Play | Phone             | 1080 × 1920              | 7      | Yes (2–8). Frame the capture at 9:16.                       |
| Google Play | 7" and 10" tablet | 1200 × 1920, 1600 × 2560 | 4 each | Optional                                                    |
| Google Play | Feature graphic   | 1024 × 500               | 1      | Yes. Brand mark and the caption of shot 1. No device frame. |
| Google Play | App icon          | 512 × 512                | 1      | Yes. Same artwork as the app icon.                          |

App Store shots for all other iPhones scale from the 6.3" set. The app is for iPhone only, so App
Store Connect needs no iPad shots.

## Shots

| #   | Screen (`_uiux.md`)                     | State to show                                                                               | Caption en-US                    | Caption pt-BR                             |
| --- | --------------------------------------- | ------------------------------------------------------------------------------------------- | -------------------------------- | ----------------------------------------- |
| 1   | M7 Needs you queue + M8 Permission card | The two live requests of the demo: a permission card for a file change, and a question card | Answer your agents from anywhere | Responda aos agentes de qualquer lugar    |
| 2   | M4 Sessions list                        | Rows from two or more projects and two computers. The tab badge shows the open requests.    | Every session on every computer  | Todas as sessões de todos os computadores |
| 3   | M5 Session transcript + composer        | A live agent reply with tool calls                                                          | Follow the work as it happens    | Acompanhe o trabalho ao vivo              |
| 4   | M9 Question card (inline in M5)         | A question with three choices and the free-text field                                       | Reply in a tap                   | Responda com um toque                     |
| 5   | M6 New session sheet                    | Computer, project, and agent pickers filled. Prompt typed.                                  | Start a session on your computer | Inicie uma sessão no seu computador       |
| 6   | M10 Computers list                      | The demo computer Online. A second computer Offline.                                        | Your computers stay in charge    | Seus computadores continuam no comando    |
| 7   | M12 Settings → Devices                  | The device list with "This phone" marked and a second phone that can be revoked             | Revoke a device at any time      | Revogue um celular a qualquer momento     |

Do not use the paywall (M2) as a store shot. Do not show prices in any shot. Do not show the name of
another mobile platform or its devices in an App Store shot (guideline 2.3.10).

An optional eighth shot can show a notification on the lock screen (M14): "Know the moment a session
needs you", "Saiba na hora quando uma sessão precisar de você". It needs a real push from the demo
computer to a store build.

## Capture notes

- For the optional notification shot, lock the phone, send a prompt that makes the demo agent ask
  for a permission, and capture the lock screen.
- Shot 7 needs two phones signed in to account A so that the device list has more than one row.
- Captions sit above the device image. Use the brand fonts and tokens from `DESIGN.md`. The
  design review approves the caption frames before upload.
- Keep the source captures and the framed exports outside this repository. Record the upload date
  and build number in the release notes for the mobile release.
