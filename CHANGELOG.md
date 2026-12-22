# Changelog

Each version's section becomes the notes of its GitHub Release and of the release center (up.yuzbit.com).
Newest first; headings look like `## v0.1.0 — 2026-12-19`. Fixes start with `Fix: `.

## v0.1.2 — 2026-12-21

- The Downloads folder is made in each user's personal folder the first time they open the app, so it is there in Files before anything is downloaded; a new one is named in English like the Photos folder, and one already there in either language is used

## v0.1.1 — 2026-12-21

- Prowlarr and Jackett installed beside the app (as YesNAS's setup does) are added as search sources by themselves: the app reads their API keys, gives them a sign-in, and adds each once, so one an admin removes stays removed
- Search settings show admins that sign-in, with Show, Copy password and a link to open the manager
- Jackett's sites can be managed while it has an admin password, when the password is saved with the search source

## v0.1.0 — 2026-12-19

- First release: a download manager that runs inside YesNAS, for links, magnets and .torrent files (aria2), with search across the Torznab sources an admin adds, speed limits and schedules, and per-user download folders checked against YesNAS permissions
- Images on Docker Hub (docker.io/yuzbit/download) and ghcr.io (ghcr.io/yuzbit/download), for amd64 and arm64
- Checks the release center for new versions, counts running copies, and reports server errors automatically, with file paths and sign-in values removed
