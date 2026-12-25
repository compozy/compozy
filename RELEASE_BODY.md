## 0.8.18 - 2026-12-25

### Bug Fixes

- Import Chrome logins on macOS 27 through the desktop app (#2555)
- Open the English changelog and restore the config reference on compozy.com (#2558)

### Performance Improvements

- Make the compozy.com docs light and send the security headers (#2559)

### Testing

- Match the login proof kit to macOS and Chrome behavior

### Release Notes

#### Fixes

##### Import Chrome logins on macOS 27

- **Import from Chrome** now works when macOS 27 blocks the Chrome folder. Before, the import stopped with no cause and no action.
- If macOS blocks the folder, the message has **Open System Settings**. In **Files & Folders**, find **CompozyOS** and turn on **Google Chrome**. Then return to CompozyOS and try again.
- The CompozyOS app reads the folder, so your agents do not receive this access. If you gave Full Disk Access to `compozy` only for this import, you can turn it off after the update.
- On macOS 27, the sync needs the open app. If the app is closed, the sync waits and continues after you open it.
