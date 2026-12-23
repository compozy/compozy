# Screenshot shot list

Capture every shot from a production build signed in to review account A (see
[`review-notes.md`](review-notes.md)). Use the demo computer data only. Do not show real
projects, email addresses, or tokens. Capture each locale with the app in its language:
`en-US` in English and `pt-BR` in Portuguese (**Settings → Language**).

Use the dark appearance for shots 1–6 and the light appearance for shots 7–8, unless the design
review picks one appearance for all. Hide the status bar clutter: full battery, full signal,
time 9:41.

## Sizes

| Store       | Device class      | Size (portrait, px)      | Count  | Required                                                    |
| ----------- | ----------------- | ------------------------ | ------ | ----------------------------------------------------------- |
| App Store   | iPhone 6.3"       | 1206 × 2622              | 7      | Yes                                                         |
| App Store   | iPhone 6.9"       | 1320 × 2868              | 7      | Optional. Without it, the 6.3" set scales up.               |
| Google Play | Phone             | 1080 × 1920              | 8      | Yes (2–8). Frame the capture at 9:16.                       |
| Google Play | 7" and 10" tablet | 1200 × 1920, 1600 × 2560 | 4 each | Optional                                                    |
| Google Play | Feature graphic   | 1024 × 500               | 1      | Yes. Brand mark and the caption of shot 1. No device frame. |
| Google Play | App icon          | 512 × 512                | 1      | Yes. Same artwork as the app icon.                          |

App Store shots for all other iPhones scale from the 6.3" set. The app is for iPhone only, so App
Store Connect needs no iPad shots.

## Shots

| #   | Screen (`_uiux.md`)                     | State to show                                                                                  | Caption en-US                        | Caption pt-BR                                    |
| --- | --------------------------------------- | ---------------------------------------------------------------------------------------------- | ------------------------------------ | ------------------------------------------------ |
| 1   | M7 Needs you queue + M8 Permission card | One permission card with a `bun test` command and the agent's choices, one question card below | Answer your agents from anywhere     | Responda aos seus agentes de qualquer lugar      |
| 2   | M4 Sessions list                        | Sections Needs you, Working, and Recent with rows from two projects. Tab badge shows 2.        | Every session on every computer      | Todas as sessões de todos os computadores        |
| 3   | M5 Session transcript + composer        | A live agent reply with a plan and a collapsed tool call. Composer with text typed.            | Follow the work as it happens        | Acompanhe o trabalho ao vivo                     |
| 4   | M9 Question card (inline in M5)         | A question with three choices and the free-text field                                          | Reply in a tap                       | Responda com um toque                            |
| 5   | M14 Notification on the lock screen     | Decrypted title "{computer} · {session title}" and the request summary                         | Know the moment a session needs you  | Saiba na hora quando uma sessão precisar de você |
| 6   | M6 New session sheet                    | Computer, project, and agent pickers filled. Prompt typed.                                     | Start a session on your computer     | Inicie uma sessão no seu computador              |
| 7   | M10 Computers list                      | The demo computer Online. A second computer Offline.                                           | Your computers stay in charge        | Seus computadores continuam no comando           |
| 8   | M12 Settings → App lock and Devices     | App lock on. The device list with "This phone" marked.                                         | Locked to you, revocable at any time | Protegido por você, revogável a qualquer momento |

Do not use the paywall (M2) as a store shot. Do not show prices in any shot.

## Capture notes

- Shot 5 needs a real push from the demo computer. Lock the phone, send a prompt that makes the
  demo agent ask for a permission, and capture the lock screen.
- Shot 8 needs two phones signed in to account A so that the device list has more than one row.
- Captions sit above the device image. Use the brand fonts and tokens from `DESIGN.md`. The
  design review approves the caption frames before upload.
- Keep the source captures and the framed exports outside this repository. Record the upload date
  and build number in the release notes for the mobile release.
