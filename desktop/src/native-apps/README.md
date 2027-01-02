# SC-010 desktop input and package proof

The desktop app starts the driver only when desktop app access is enabled on macOS, Windows or Linux with X11. Do not release app control on a system without both input results.
The Mac also needs a valid notarization ticket and a release that accepts both Apple teams.

## Physical input

Use the same commit as the CI run. Use a local desktop with Bun and a blank text editor.
Stop input automation. Disconnect remote control software. Do not type private data.

| System  | Requirements                                                                                                        |
| ------- | ------------------------------------------------------------------------------------------------------------------- |
| macOS   | Xcode Command Line Tools. Permit Input Monitoring for the terminal. Restart the terminal after a permission change. |
| Windows | An interactive desktop, LLVM Clang on PATH, Visual Studio C++ Build Tools and the Windows SDK.                      |
| Linux   | An Xorg session with XI2 2.1 and XTEST. On Ubuntu, install build-essential, libxi-dev, libxres-dev and libxtst-dev. |

Run this command from the repository root.

```sh
bun desktop/src/native-apps/proof.ts physical
```

1. Wait for the typing instruction.
2. Select the blank editor.
3. For two minutes, alternate short keystrokes and mouse movements. Press and release at least 125 keys.
4. Keep the JSONL file that the command identifies. A new run of the same mode replaces that file.

The detector reports key presses and releases separately. Each pointer sample counts once.
PASS requires at least 250 keyboard events, 250 mouse events and zero classification errors across all samples.
The operator supplies the physical label. Compare the event count with the actions you took.
This run cannot count events that the OS never delivered. Reject the result if a device stops reporting.

## Entrada física

Use o mesmo commit do CI. Abra um editor vazio no desktop local. Desative a automação e o controle remoto.
Use os requisitos da tabela acima. No macOS, permita o Monitoramento de Entrada para o terminal. Reinicie o terminal.

1. Na raiz do repositório, execute `bun desktop/src/native-apps/proof.ts physical`.
2. Quando aparecer a instrução, selecione o editor vazio.
3. Durante dois minutos, alterne a digitação com movimentos do mouse. Pressione e solte pelo menos 125 teclas.
4. Evite dados privados. Guarde o JSONL antes de repetir a prova.

PASS exige 250 eventos de teclado, 250 de mouse e zero erros em todas as amostras.
Rejeite o resultado se algum dispositivo deixar de registrar eventos.

## Synthetic input and signing

Run **Desktop input and notarization proof** from Actions on the candidate commit.
Before the new workflow reaches the default branch, use **Release** on the candidate branch.
Set `release_ref` to the candidate SHA. Select the beta channel and a valid candidate version.
Set `macos_signing_check=true`. Keep `windows_signing_check=false`. This starts the same synthetic jobs and the existing Mac signing check.

The jobs retain the input records and archive receipts for 14 days.
Windows checks a real window, process creation time and token integrity before the SendInput test.
The test rejects a different window and a simulated lower integrity limit.
It does not exercise a UAC prompt, screen lock or Remote Desktop. SC-008 covers those cases.
Windows uses SendInput and low-level hooks. Linux uses XTEST and XI2 under Xvfb.
The X11 test checks the owner of a window with a false PID property.
It checks the process start time and rejects another window and a simulated polkit prompt.
Xvfb does not verify a local login, a screen lock or a real security prompt.
The hosted Macs pass native Quartz events directly to the callback. This does not verify the global event tap.
On a dedicated Mac with Input Monitoring and Accessibility permission, also run the live command below.
Use the same command on an interactive Windows desktop or Xorg if a runner lacks an interactive session.

```sh
bun desktop/src/native-apps/proof.ts synthetic
```

Keep the desktop idle. This command sends 125 key pairs and 250 pointer movements.
It uses F18 on macOS, F24 on Windows and left Shift on X11. Disable shortcuts for the test key first.
PASS requires exactly 500 synthetic events in the expected order. Extra events, missing events and lost connections fail the run.
Retain the separate physical and live synthetic reports from `desktop/.artifacts/sc-010/`.
A Quartz callback result alone cannot authorize release.

The signed job verifies the Mac ZIP, the nested signature, the Apple Events entitlement and the notarization ticket.
It also submits the signed DMG to Apple and verifies its ticket. Neither path publishes a release.

## Integration boundary

Start one `watchInput` per desktop with `join(process.resourcesPath, "native-apps")`.
Block input before `ready` and after `unavailable`. Invalidate the epoch on each physical sample.
Device changes on X11 require a new observer. Wayland is unsupported.
The detector classifies OS event sources. Virtual hardware can appear physical. Do not use this signal as proof of identity.

Use `packagedDriver` with a private socket and the host's capability manifest.
Keep the socket path within 103 UTF-8 bytes on macOS and 107 on Linux.
The launch environment disables telemetry and update checks.
The host must never forward arbitrary tools or update commands.
The [pinned release](https://github.com/trycua/cua/releases/tag/cua-driver-rs-v0.91.0) contains the MIT license and third-party notices.
The staging script checks the archive before extraction. It copies only the selected CLI files and notices.
The package excludes the injector, the SDK, Wayland helpers and cua-perception.
The [upstream CLI](https://github.com/trycua/cua/blob/cb5bef92c6c4c0acaa693a6ba6b2247d16a0f5c0/libs/cua-driver/rust/crates/cua-driver/src/cli.rs)
separates the service from update commands. The service still registers a check_for_update tool. Keep it private.
