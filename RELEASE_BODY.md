## 0.8.16 - 2026-12-23

### Bug Fixes

- Keep session images in memory and behind the app lock (#2477)
- Align phone request limits and sign-in quotas (#2478)
- Omit the bytes of tool images from phone reads (#2476)
- Accept only our links in the phone app and turn remote updates off (#2487)
- Stop the crash and the blank screen of the phone app after a sign-out (#2488)
- Keep the keyboard and the pointer in the correct place in desktop Browser pages (#2483)
- Remove the daemon configuration race and stabilize cloud integration tests (#2486)

### Features

- Add view options and filters to the phone session list (#2475)

### Performance Improvements

- Keep the mobile app responsive in live sessions (#2479)
- Reduce the size of the session reads that serve a phone (#2480)
