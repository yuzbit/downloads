# Downloads for YesNAS

A download manager that sits inside YesNAS as an embedded app, like the photo album.

- Links (http, https, ftp), magnets and .torrent files, run by aria2 inside the image.
- Sign-in is YesNAS's single sign-on; each user sees their own downloads, admins see everyone's.
- Before saving, it asks YesNAS whether the user may write to the folder. Finished files are given to that user.
- Search goes to the Torznab sources an admin adds (for example Jackett or Prowlarr). No sites are built in.
- The app and aria2's control port listen on 127.0.0.1 only. Only the BT port (6881) faces the network.

## Build and run

    make image
    docker compose up -d

Register the app in YesNAS: an embedded app `downloads` with upstream `http://127.0.0.1:18090`, and a single sign-on
client whose return address is `<YesNAS address>/apps/downloads/auth/callback`. Put the client ID, its secret and the
app's import token in `.env` as DL_CLIENT_ID, DL_CLIENT_SECRET and DL_IMPORT_TOKEN.
