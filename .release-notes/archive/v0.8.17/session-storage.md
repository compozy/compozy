---
title: Old session files become smaller in the background
type: highlight
---

CompozyOS now stores each long tool input or output one time in a session database. Earlier releases
often stored the same text more than one time.

**The local background process (daemon) also converts the databases of your stopped sessions.** Their
files become smaller, and the content of the sessions does not change. There is no setting, and you do not
have to do anything. A file that has little space to return keeps its size.

- **Start.** The conversion starts two minutes after the daemon is ready. It converts one database at a
  time, and the largest is first. A restart does not repeat finished sessions.
- **CPU.** The conversion uses up to 25% of one CPU core on average while old databases remain. One step can
  use a full core for a short time.
- **Disk space.** For a short time, the disk holds a second copy of one database. The conversion of a
  database needs free space of its file size plus 256 MiB. Without that space, the daemon tries again later.
- **Your work is first.** If you open a session during its conversion, the conversion stops and continues
  later. For a very large database, the session can take longer to open.

## Migration notes

- **First start.** The first start after the upgrade opens each session database one time to update it. With
  many sessions, this start can take longer than usual.
- **Earlier releases.** An earlier release refuses the upgraded databases. Restore a complete pre-upgrade
  backup before you run an earlier release.
