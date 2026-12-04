package com.mdibrahim.mclipboard;

import android.app.PendingIntent;
import android.content.Intent;
import android.graphics.drawable.Icon;
import android.service.quicksettings.Tile;
import android.service.quicksettings.TileService;

/** The Quick Settings tile: tapping it sends whatever is copied to the paired PC. */
public class ClipTileService extends TileService {

    @Override
    public void onStartListening() {
        super.onStartListening();
        Tile t = getQsTile();
        if (t == null) return;
        t.setLabel("M Clipboard");
        t.setIcon(Icon.createWithResource(this, R.drawable.tile_icon));
        if (android.os.Build.VERSION.SDK_INT >= 29) t.setSubtitle("Send the clipboard to the PC");
        t.setState(Tile.STATE_INACTIVE);
        t.updateTile();
    }

    @Override
    public void onClick() {
        super.onClick();
        Intent i = new Intent(this, ClipSendActivity.class);
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (android.os.Build.VERSION.SDK_INT >= 34) {
            PendingIntent pi = PendingIntent.getActivity(this, 0, i,
                    PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
            startActivityAndCollapse(pi);
        } else {
            startActivityAndCollapse(i);
        }
    }
}
