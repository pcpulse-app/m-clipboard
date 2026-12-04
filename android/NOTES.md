# M Clipboard (Android)

Sends whatever is copied on the phone to the paired PC over the LAN. No cloud, no account.

## Layout
    AndroidManifest.xml
    build.sh                      aapt2 + javac + d8 + apksigner (JDK 17, build-tools 34)
    src/com/mdibrahim/mclipboard/
        MainActivity.java         the app screen: send box, devices, history, updater
        Sender.java               headless send path used by the Quick Settings tile
        ClipTileService.java      the Quick Settings tile itself
        ClipSendActivity.java     invisible one-shot screen that reads the clipboard and sends
        ApkProvider.java          serves the downloaded update to the installer
    res/                          theme, colors, launcher icons, tile icon

## Wire protocol (unchanged since 1.0, shared with the Windows app)
- Discovery: UDP broadcast to 255.255.255.255:47832 every 4s,
  {"magic":"mclip1","id","name","kind","port":47831}. Peers answer the same shape.
- Send: TCP POST /clip to peer:47831, body
  {"magic":"mclip1","id","clip","text","ts"}. 200 = accepted, 403 = sender not trusted.
- Trust is per device id, stored in SharedPreferences ("trusted" JSON).

## Quick Settings tile (1.5.0)
Android 10+ refuses clipboard reads to anything that is not the focused app, so a tile
cannot read the clipboard itself. The tile launches ClipSendActivity, a transparent,
no-history activity that grabs focus, reads the clipboard, posts it with Sender and closes.
Sender first tries the last known address of each trusted device (cached by MainActivity's
discovery loop, prefs key "peercache"), then falls back to a 2.4s discovery burst.

## Build
    export KPW=$(cat ~/.vault/m-clipboard-apk-keystore-cad638/password)
    ./build.sh          -> MClipboard.apk (versionCode/versionName from the manifest)

Signing key: mclipboard.jks (alias mclip), kept local and in the vault, never committed.
Keep versionCode, versionName and MainActivity.VERSION in step; the in-app updater reads
https://api.github.com/repos/pcpulse-app/m-clipboard/releases/latest and compares tag_name.

## Not verified
Nothing in this project has been run on a real phone or a real PC from this workspace:
there is no Android runtime here. Builds are checked by compiling, by inspecting the
packaged manifest and resources, and by the wire format being identical to the shipped
1.4.2 path.
