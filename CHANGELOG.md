# Changelog

Each version's section becomes the notes of its GitHub Release and of the release center (up.yuzbit.com).
Newest first; headings look like `## v0.1.0 — 2026-12-19`. Fixes start with `Fix: `.

## v0.1.0 — 2026-12-19

- First release: a download manager that runs inside YesNAS, for links, magnets and .torrent files (aria2), with search across the Torznab sources an admin adds, speed limits and schedules, and per-user download folders checked against YesNAS permissions
- Images on Docker Hub (docker.io/yuzbit/download) and ghcr.io (ghcr.io/yuzbit/download), for amd64 and arm64
- Checks the release center for new versions, counts running copies, and reports server errors automatically, with file paths and sign-in values removed
