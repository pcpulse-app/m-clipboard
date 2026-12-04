package com.mdibrahim.mclipboard;

import android.app.Activity;
import android.content.ClipboardManager;
import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.ViewGroup;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

/** One-shot invisible screen: reads the clipboard, sends it, closes.
 *  It has to be an activity because Android 10+ only lets the focused app read the clipboard. */
public class ClipSendActivity extends Activity {
    private final Handler ui = new Handler(Looper.getMainLooper());
    private TextView pill;
    private int tries = 0;
    private boolean sent = false;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        LinearLayout root = new LinearLayout(this);
        root.setGravity(Gravity.CENTER);
        root.setBackgroundColor(Color.TRANSPARENT);
        pill = new TextView(this);
        pill.setText("Sending to your PC…");
        pill.setTextColor(Color.WHITE);
        pill.setTextSize(14);
        pill.setTypeface(Typeface.DEFAULT_BOLD);
        GradientDrawable g = new GradientDrawable();
        g.setColor(Color.rgb(20, 20, 20));
        g.setCornerRadius(dp(40));
        g.setStroke(dp(2), Color.rgb(230, 57, 70));
        pill.setBackground(g);
        pill.setPadding(dp(22), dp(14), dp(22), dp(14));
        root.addView(pill, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        setContentView(root);
        ui.postDelayed(this::grab, 300);
    }

    @Override
    public void onWindowFocusChanged(boolean has) {
        super.onWindowFocusChanged(has);
        if (has) ui.postDelayed(this::grab, 120);
    }

    int dp(int v) { return (int) (v * getResources().getDisplayMetrics().density); }

    void grab() {
        if (sent) return;
        String text = null;
        try {
            ClipboardManager cm = (ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
            if (cm != null && cm.hasPrimaryClip() && cm.getPrimaryClip() != null
                    && cm.getPrimaryClip().getItemCount() > 0) {
                CharSequence t = cm.getPrimaryClip().getItemAt(0).getText();
                if (t != null) text = t.toString();
            }
        } catch (Exception ignored) {}
        if (text == null || text.trim().isEmpty()) {
            if (++tries < 5) { ui.postDelayed(this::grab, 160); return; }
            finishWith("Clipboard is empty");
            return;
        }
        sent = true;
        final String payload = text.length() > Sender.MAX_CLIP ? text.substring(0, Sender.MAX_CLIP) : text;
        final Context app = getApplicationContext();
        new Thread(() -> {
            final String msg = Sender.send(app, payload);
            ui.post(() -> finishWith(msg));
        }, "tile-send").start();
    }

    void finishWith(String msg) {
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show();
        finish();
        overridePendingTransition(0, 0);
    }
}
