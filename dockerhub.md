# Downloads for YesNAS

A download manager for [YesNAS](https://www.yesnas.com), the private AI NAS. It runs inside YesNAS as an app of its own: paste a link, a magnet or a .torrent file, and it downloads straight into your NAS folders.

[Website](https://www.yesnas.com) · [GitHub](https://github.com/yuzbit/downloads)

- **Links, magnets and torrents**: http, https, ftp and BitTorrent, run by aria2 inside the image.
- **Signed in with YesNAS**: each person sees their own downloads, and admins see everyone's.
- **Saved where you choose**: YesNAS checks that you may write to the folder, and finished files belong to you.
- **Search**: through Torznab sources an admin adds, such as Jackett or Prowlarr. No sites are built in.
- **Speed limits and schedules**.
- **Safe by default**: the web page and aria2's control port listen on 127.0.0.1 only. Only the BT port (6881) faces the network.

## Install

**From YesNAS (recommended):** open **Apps → App Center** and install **Downloads** under Recommended. YesNAS sets up sign-in, the folders and the address for you, and shows the app in its menu.

## By hand, with Docker Compose

The app needs YesNAS on the same machine: YesNAS signs people in and decides who may write where. Put this `compose.yaml` in a folder of its own:

```yaml
services:
  server:
    image: yuzbit/download:latest
    # host network: YesNAS reaches the app on 127.0.0.1, and peers reach aria2 on the BT port
    network_mode: host
    environment:
      DL_ADDR: 127.0.0.1:18090
      DL_HOST_URL: ${YESNAS_URL}
      DL_APP_ID: downloads
      DL_CLIENT_ID: ${CLIENT_ID}
      DL_CLIENT_SECRET: ${CLIENT_SECRET}
      DL_IMPORT_TOKEN: ${IMPORT_TOKEN}
      DL_HOST_MOUNTS: /mnt:/host/mnt,/data:/host/data
      DL_PEER_PORT: "6881"
    volumes:
      - ./config:/config
      - /etc/localtime:/etc/localtime:ro
      # downloads go into storage; rslave: pools and drives added later appear by themselves
      - type: bind
        source: /mnt
        target: /host/mnt
        bind:
          propagation: rslave
      - type: bind
        source: /data
        target: /host/data
        bind:
          propagation: rslave
          create_host_path: false
    restart: unless-stopped
```

Then, in YesNAS, register an embedded app `downloads` with the upstream `http://127.0.0.1:18090`, and a single sign-on client whose return address is `<YesNAS address>/apps/downloads/auth/callback`. Put the values in `.env` next to `compose.yaml`, and start it:

```bash
docker compose up -d
```

| Variable | Default | What it is |
| --- | --- | --- |
| `DL_HOST_URL` | `http://127.0.0.1:8088` | Where the app reaches YesNAS on this machine |
| `DL_CLIENT_ID`, `DL_CLIENT_SECRET` | | The single sign-on client from YesNAS |
| `DL_IMPORT_TOKEN` | | The token YesNAS gave the app |
| `DL_ADDR` | `127.0.0.1:18090` | Address of the web page |
| `DL_APP_ID` | `downloads` | The app's ID in YesNAS; the page is at `/apps/<id>/` |
| `DL_HOST_MOUNTS` | `/mnt:/host/mnt,/data:/host/data` | How NAS folders map to folders in the container |
| `DL_PEER_PORT` | `6881` | The BitTorrent port, TCP and UDP. Open it on your router for faster downloads |
| `DL_RPC_PORT` | `16800` | aria2's control port, on 127.0.0.1 only |

`/config` holds the app's settings and the list of downloads.

## Tags

`latest` and each version. The same image is on `ghcr.io/yuzbit/download`, for amd64 and arm64.
