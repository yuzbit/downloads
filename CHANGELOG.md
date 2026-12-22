# Changelog

Each version's section becomes the notes of its GitHub Release and of the release center (up.yuzbit.com).
Newest first; headings look like `## v0.1.0 — 2026-12-19`. Fixes start with `Fix: `.

## v0.1.6 — 2026-12-22

- Save to shows the folder as YesNAS's Files does, such as My Files/Downloads (needs YesNAS 0.8.12)

## v0.1.5 — 2026-12-22

- Pausing, resuming, starting, retrying, removing and scheduling downloads each say in a message how it went, and why when it failed

## v0.1.4 — 2026-12-22

- Sites: the count at the top is of sites, a site in both Prowlarr and Jackett once, and says how many are in both; each search source has a checkbox, so the list can show the sites of one only

## v0.1.3 — 2026-12-22

- Prowlarr and Jackett installed beside the app start with sites: every public site that answers from the NAS is turned on once, a site both have only in the one that answered faster
- A search with no site to ask says so, with a button to choose sites, instead of ending at once with nothing
- Content filter in Search settings: hide adult content (by the site's category and words in the title) and violent or gory content, both on by default, and blocked words of an admin's own; it applies to everyone, and the results say how many were filtered. Adult-only sites aren't turned on while adult content is hidden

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
