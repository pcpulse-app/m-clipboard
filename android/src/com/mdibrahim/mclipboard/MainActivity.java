package com.mdibrahim.mclipboard;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.Locale;
import java.util.Map;

import javax.net.ssl.HttpsURLConnection;

public class MainActivity extends Activity {
    static final int CLIP_PORT = 47831;
    static final int DISC_PORT = 47832;
    static final String MAGIC = "mclip1";
    static final String VERSION = "1.5.0";
    static final int MAX_HISTORY = 100;
    static final int MAX_CLIP = 512 * 1024;
    static final int RED = Color.rgb(230, 57, 70);
    static final int BG = Color.BLACK;
    static final int CARD = Color.rgb(20, 20, 20);
    static final int DIM = Color.rgb(154, 154, 154);
    static final int GREEN = Color.rgb(57, 211, 83);

    SharedPreferences prefs;
    String deviceId, deviceName;
    final JSONObject trusted = new JSONObject();        // id -> name
    final JSONArray history = new JSONArray();          // {id,text,from,ts}
    final Map<String, Peer> peers = new LinkedHashMap<>(); // id -> Peer
    final Handler ui = new Handler(Looper.getMainLooper());

    LinearLayout devicesBox, historyBox;
    EditText sendBox;
    volatile boolean running = true;

    static class Peer {
        String id, name, kind, addr;
        int port;
        long lastSeen;
        boolean trusted;
    }

    // ---------------- lifecycle ----------------

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        prefs = getSharedPreferences("mclip", MODE_PRIVATE);
        deviceId = prefs.getString("id", null);
        if (deviceId == null) {
            deviceId = "phone-" + System.nanoTime();
            prefs.edit().putString("id", deviceId).apply();
        }
        deviceName = prefs.getString("name", android.os.Build.MODEL);
        try {
            String t = prefs.getString("trusted", "{}");
            JSONObject o = new JSONObject(t);
            for (Iterator<String> it = o.keys(); it.hasNext(); ) {
                String k = it.next();
                trusted.put(k, o.getString(k));
            }
            JSONArray h = new JSONArray(prefs.getString("history", "[]"));
            for (int i = 0; i < h.length() && i < MAX_HISTORY; i++) history.put(h.getJSONObject(i));
        } catch (Exception ignored) {}

        buildUI();
        startNet();
        ui.postDelayed(() -> doCheck(false), 2500);
    }

    @Override
    protected void onDestroy() {
        running = false;
        super.onDestroy();
    }

    // ---------------- UI ----------------

    GradientDrawable cardBg() {
        GradientDrawable g = new GradientDrawable();
        g.setColor(CARD);
        g.setCornerRadius(dp(12));
        g.setStroke(dp(1), Color.rgb(38, 38, 38));
        return g;
    }

    int dp(int v) { return (int) (v * getResources().getDisplayMetrics().density); }

    Button actionButton(String label) {
        Button b = new Button(this);
        b.setText(label);
        b.setTextColor(Color.WHITE);
        GradientDrawable g = new GradientDrawable();
        g.setColor(RED);
        g.setCornerRadius(dp(20));
        b.setBackground(g);
        b.setAllCaps(false); b.setTextSize(13); b.setMinHeight(0); b.setMinimumHeight(0); b.setMinWidth(0); b.setMinimumWidth(0);
        b.setPadding(dp(14), dp(6), dp(14), dp(6));
        return b;
    }

    Button ghostButton(String label) {
        Button b = new Button(this);
        b.setText(label);
        b.setTextColor(DIM);
        GradientDrawable g = new GradientDrawable();
        g.setColor(Color.TRANSPARENT);
        g.setCornerRadius(dp(10));
        g.setStroke(dp(1), Color.rgb(60, 60, 60));
        g.setCornerRadius(dp(20));
        b.setBackground(g);
        b.setAllCaps(false); b.setTextSize(13); b.setMinHeight(0); b.setMinimumHeight(0); b.setMinWidth(0); b.setMinimumWidth(0);
        b.setPadding(dp(14), dp(6), dp(14), dp(6));
        return b;
    }

    void buildUI() {
        getWindow().setStatusBarColor(BG);
        getWindow().setNavigationBarColor(BG);

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(BG);

        // header
        LinearLayout header = new LinearLayout(this);
        header.setOrientation(LinearLayout.HORIZONTAL);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(dp(16), dp(14), dp(16), dp(14));
        TextView title = new TextView(this);
        title.setText("M Clipboard");
        title.setTextColor(Color.WHITE);
        title.setTextSize(20);
        title.setTypeface(Typeface.DEFAULT_BOLD);
        header.addView(title, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        Button upd = ghostButton("Updates");
        upd.setOnClickListener(v -> checkUpdate());
        header.addView(upd);
        root.addView(header);

        View sep = new View(this);
        sep.setBackgroundColor(Color.rgb(38, 38, 38));
        root.addView(sep, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(1)));

        ScrollView scroll = new ScrollView(this);
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        body.setPadding(dp(16), dp(12), dp(16), dp(24));
        scroll.addView(body);
        root.addView(scroll, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));

        // send card
        LinearLayout sendCard = new LinearLayout(this);
        sendCard.setOrientation(LinearLayout.VERTICAL);
        sendCard.setBackground(cardBg());
        sendCard.setPadding(dp(12), dp(12), dp(12), dp(12));
        body.addView(sendCard, margins(0, 0, 0, dp(12)));

        sendBox = new EditText(this);
        sendBox.setHint("Type or paste here...");
        sendBox.setHintTextColor(DIM);
        sendBox.setTextColor(Color.WHITE);
        sendBox.setBackgroundColor(Color.TRANSPARENT);
        sendBox.setMinLines(2);
        sendBox.setGravity(Gravity.TOP | Gravity.START);
        sendCard.addView(sendBox);

        LinearLayout sendRow = new LinearLayout(this);
        sendRow.setOrientation(LinearLayout.HORIZONTAL);
        sendRow.setGravity(Gravity.END);
        Button paste = ghostButton("Paste");
        paste.setOnClickListener(v -> pasteIntoBox());
        Button send = actionButton("Send to devices");
        send.setOnClickListener(v -> sendFromBox());
        LinearLayout.LayoutParams lp1 = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp1.setMargins(dp(8), dp(8), 0, 0);
        sendRow.addView(paste, lp1);
        sendRow.addView(send, lp1);
        sendCard.addView(sendRow);

        // quick settings tile
        LinearLayout tileCard = new LinearLayout(this);
        tileCard.setOrientation(LinearLayout.VERTICAL);
        tileCard.setBackground(cardBg());
        tileCard.setPadding(dp(12), dp(12), dp(12), dp(12));
        body.addView(tileCard, margins(0, 0, 0, dp(12)));

        TextView tileTitle = new TextView(this);
        tileTitle.setText("Quick tile");
        tileTitle.setTextColor(Color.WHITE);
        tileTitle.setTextSize(14);
        tileTitle.setTypeface(Typeface.DEFAULT_BOLD);
        tileCard.addView(tileTitle);

        TextView tileDesc = new TextView(this);
        tileDesc.setText("Copy anything, pull down the notification shade, tap M Clipboard. It goes to your PC without opening the app.");
        tileDesc.setTextColor(DIM);
        tileDesc.setTextSize(12);
        tileDesc.setPadding(0, dp(6), 0, 0);
        tileCard.addView(tileDesc);

        Button addTile = actionButton("Add tile to Quick Settings");
        addTile.setOnClickListener(v -> requestTile());
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.setMargins(0, dp(10), 0, 0);
        tileCard.addView(addTile, tlp);

        // devices
        TextView devLabel = sectionLabel("Devices on network");
        body.addView(devLabel);
        devicesBox = new LinearLayout(this);
        devicesBox.setOrientation(LinearLayout.VERTICAL);
        body.addView(devicesBox, margins(0, 0, 0, dp(12)));

        TextView hint = new TextView(this);
        hint.setText("Devices find each other automatically on the same Wi-Fi. Tap Trust the first time.");
        hint.setTextColor(DIM);
        hint.setTextSize(12);
        hint.setPadding(0, 0, 0, dp(8));
        body.addView(hint, margins(0, 0, 0, dp(12)));

        // history
        LinearLayout histHead = new LinearLayout(this);
        histHead.setOrientation(LinearLayout.HORIZONTAL);
        histHead.setGravity(Gravity.CENTER_VERTICAL);
        TextView histLabel = sectionLabel("History");
        histHead.addView(histLabel, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        Button clear = ghostButton("Clear");
        clear.setOnClickListener(v -> {
            synchronized (history) { while (history.length() > 0) history.remove(0); }
            saveAll();
            refreshUI();
        });
        histHead.addView(clear);
        body.addView(histHead);

        historyBox = new LinearLayout(this);
        historyBox.setOrientation(LinearLayout.VERTICAL);
        body.addView(historyBox);

        TextView credit = new TextView(this);
        credit.setText("Designed by Mohamed Ibrahim © 2027");
        credit.setTextColor(DIM);
        credit.setTextSize(11);
        credit.setGravity(Gravity.CENTER);
        credit.setPadding(0, dp(24), 0, 0);
        body.addView(credit);

        root.setLayoutDirection(View.LAYOUT_DIRECTION_LTR);
        setContentView(root);
        refreshUI();
    }

    TextView sectionLabel(String s) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextColor(Color.WHITE);
        t.setTextSize(15);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setPadding(0, dp(4), 0, dp(8));
        return t;
    }

    LinearLayout.LayoutParams margins(int l, int t, int r, int b) {
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        p.setMargins(l, t, r, b);
        return p;
    }

    class IconView extends View {
        int kind; boolean done;
        Paint pt = new Paint(Paint.ANTI_ALIAS_FLAG);
        IconView(Context c, int kind) { super(c); this.kind = kind; }
        @Override protected void onMeasure(int w, int h) { setMeasuredDimension(dp(34), dp(34)); }
        @Override protected void onDraw(Canvas cv) {
            float u = getWidth() / 36f;
            pt.setStyle(Paint.Style.FILL);
            pt.setColor(done ? GREEN : (kind == 0 ? Color.rgb(60, 60, 60) : RED));
            cv.drawCircle(getWidth() / 2f, getHeight() / 2f, getWidth() / 2f, pt);
            pt.setStyle(Paint.Style.STROKE);
            pt.setStrokeWidth(2.2f * u);
            pt.setStrokeCap(Paint.Cap.ROUND);
            pt.setColor(Color.WHITE);
            if (kind == 0) {
                cv.drawLine(12 * u, 12 * u, 24 * u, 24 * u, pt);
                cv.drawLine(24 * u, 12 * u, 12 * u, 24 * u, pt);
            } else if (done) {
                cv.drawLine(10 * u, 18 * u, 15.5f * u, 24 * u, pt);
                cv.drawLine(15.5f * u, 24 * u, 26 * u, 12 * u, pt);
            } else {
                cv.drawRoundRect(14 * u, 8 * u, 27 * u, 24 * u, 3 * u, 3 * u, pt);
                cv.drawRoundRect(9 * u, 12 * u, 22 * u, 28 * u, 3 * u, 3 * u, pt);
            }
        }
    }

    void refreshUI() {
        // devices
        devicesBox.removeAllViews();
        synchronized (peers) {
            if (peers.isEmpty()) {
                TextView e = new TextView(this);
                e.setText("No other devices found yet");
                e.setTextColor(DIM);
                e.setGravity(Gravity.CENTER);
                e.setPadding(0, dp(14), 0, dp(14));
                devicesBox.addView(e);
            }
            for (Peer p : peers.values()) {
                boolean online = System.currentTimeMillis() - p.lastSeen < 25000;
                LinearLayout card = new LinearLayout(this);
                card.setOrientation(LinearLayout.HORIZONTAL);
                card.setGravity(Gravity.CENTER_VERTICAL);
                card.setBackground(cardBg());
                card.setPadding(dp(12), dp(10), dp(12), dp(10));
                View dot = new View(this);
                GradientDrawable dg = new GradientDrawable();
                dg.setShape(GradientDrawable.OVAL);
                dg.setColor(online ? GREEN : Color.rgb(85, 85, 85));
                dot.setBackground(dg);
                LinearLayout.LayoutParams dl = new LinearLayout.LayoutParams(dp(9), dp(9));
                dl.setMargins(0, 0, dp(10), 0);
                card.addView(dot, dl);
                LinearLayout info = new LinearLayout(this);
                info.setOrientation(LinearLayout.VERTICAL);
                TextView nm = new TextView(this);
                nm.setText(p.name == null || p.name.isEmpty() ? "Device" : p.name);
                nm.setTextColor(Color.WHITE);
                nm.setTextSize(15);
                info.addView(nm);
                TextView kd = new TextView(this);
                kd.setText(("phone".equals(p.kind) ? "Phone" : "Computer") + " · " + (online ? "Online" : "Offline"));
                kd.setTextColor(DIM);
                kd.setTextSize(11);
                info.addView(kd);
                card.addView(info, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
                if (p.trusted) {
                    TextView badge = new TextView(this);
                    badge.setText("Trusted");
                    badge.setTextColor(GREEN);
                    badge.setTextSize(12);
                    badge.setSingleLine(true);
                    card.addView(badge);
                } else {
                    Button tr = actionButton("Trust");
                    tr.setOnClickListener(v -> trustPeer(p.id));
                    card.addView(tr);
                }
                IconView xb = new IconView(this, 0);
                xb.setOnClickListener(v -> {
                    synchronized (peers) { peers.remove(p.id); }
                    trusted.remove(p.id);
                    saveAll();
                    refreshUI();
                });
                LinearLayout.LayoutParams xl = new LinearLayout.LayoutParams(dp(34), dp(34));
                xl.setMargins(dp(8), 0, 0, 0);
                card.addView(xb, xl);
                LinearLayout.LayoutParams cp = margins(0, 0, 0, dp(8));
                devicesBox.addView(card, cp);
            }
        }

        // history
        historyBox.removeAllViews();
        synchronized (history) {
            if (history.length() == 0) {
                TextView e = new TextView(this);
                e.setText("Nothing copied yet");
                e.setTextColor(DIM);
                e.setGravity(Gravity.CENTER);
                e.setPadding(0, dp(14), 0, dp(14));
                historyBox.addView(e);
            }
            for (int i = 0; i < history.length(); i++) {
                try {
                    JSONObject c = history.getJSONObject(i);
                    LinearLayout card = new LinearLayout(this);
                    card.setOrientation(LinearLayout.VERTICAL);
                    card.setBackground(cardBg());
                    card.setPadding(dp(12), dp(10), dp(12), dp(10));
                    TextView txt = new TextView(this);
                    String t = c.getString("text");
                    if (t.length() > 300) t = t.substring(0, 300) + "…";
                    txt.setText(t);
                    txt.setTextColor(Color.WHITE);
                    txt.setTextSize(14);
                    txt.setMaxLines(5);
                    LinearLayout row = new LinearLayout(this);
                    row.setOrientation(LinearLayout.HORIZONTAL);
                    row.addView(txt, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
                    final IconView cb = new IconView(this, 1);
                    final String fullText = c.getString("text");
                    cb.setOnClickListener(v -> {
                        setClipboard(fullText);
                        cb.done = true; cb.invalidate();
                        cb.animate().scaleX(1.25f).scaleY(1.25f).setDuration(120).withEndAction(() -> cb.animate().scaleX(1f).scaleY(1f).setDuration(120).start()).start();
                        cb.postDelayed(() -> { cb.done = false; cb.invalidate(); }, 1200);
                    });
                    LinearLayout.LayoutParams bl = new LinearLayout.LayoutParams(dp(34), dp(34));
                    bl.setMargins(dp(8), 0, 0, 0);
                    row.addView(cb, bl);
                    card.addView(row);
                    TextView meta = new TextView(this);
                    meta.setText("From: " + c.getString("from") + " · " + fmt(c.getLong("ts")));
                    meta.setTextColor(RED);
                    meta.setTextSize(11);
                    meta.setPadding(0, dp(6), 0, 0);
                    card.addView(meta);
                    final String full = c.getString("text");
                    historyBox.addView(card, margins(0, 0, 0, dp(8)));
                } catch (Exception ignored) {}
            }
        }
    }

    String fmt(long ts) {
        return new SimpleDateFormat("hh:mm a", Locale.getDefault()).format(new Date(ts));
    }

    void toast(String s) {
        ui.post(() -> Toast.makeText(this, s, Toast.LENGTH_SHORT).show());
    }

    // ---------------- clipboard ----------------

    void setClipboard(String text) {
        ClipboardManager cm = (ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
        cm.setPrimaryClip(ClipData.newPlainText("mclip", text));
    }

    void pasteIntoBox() {
        ClipboardManager cm = (ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
        if (cm.hasPrimaryClip() && cm.getPrimaryClip() != null && cm.getPrimaryClip().getItemCount() > 0) {
            CharSequence t = cm.getPrimaryClip().getItemAt(0).getText();
            if (t != null) sendBox.setText(t);
        }
    }

    void sendFromBox() {
        String t = sendBox.getText().toString();
        if (t.isEmpty()) return;
        sendBox.setText("");
        addHistory(t, deviceName);
        setClipboard(t);
        broadcast(t);
        refreshUI();
        toast("Sent ✓");
    }

    // ---------------- storage ----------------

    void saveAll() {
        try {
            prefs.edit()
                    .putString("name", deviceName)
                    .putString("trusted", trusted.toString())
                    .putString("history", history.toString())
                    .apply();
        } catch (Exception ignored) {}
    }

    void addHistory(String text, String from) {
        try {
            JSONObject c = new JSONObject();
            c.put("id", System.nanoTime() + "");
            c.put("text", text);
            c.put("from", from);
            c.put("ts", System.currentTimeMillis());
            synchronized (history) {
                JSONArray n = new JSONArray();
                n.put(c);
                for (int i = 0; i < history.length() && i < MAX_HISTORY - 1; i++) n.put(history.get(i));
                while (history.length() > 0) history.remove(0);
                for (int i = 0; i < n.length(); i++) history.put(n.get(i));
            }
            saveAll();
        } catch (Exception ignored) {}
    }

    void trustPeer(String id) {
        try {
            Peer p;
            synchronized (peers) { p = peers.get(id); }
            trusted.put(id, p != null ? p.name : "Device");
            if (p != null) p.trusted = true;
            saveAll();
            refreshUI();
        } catch (Exception ignored) {}
    }

    // ---------------- networking ----------------

    void startNet() {
        new Thread(this::announceLoop, "announce").start();
        new Thread(this::discoverLoop, "discover").start();
        new Thread(this::serverLoop, "server").start();
        ui.postDelayed(new Runnable() {
            public void run() {
                refreshUI();
                ui.postDelayed(this, 5000);
            }
        }, 5000);
    }

    void announceLoop() {
        while (running) {
            DatagramSocket s = null;
            try {
                s = new DatagramSocket();
                s.setBroadcast(true);
                JSONObject m = new JSONObject();
                m.put("magic", MAGIC);
                m.put("id", deviceId);
                m.put("name", deviceName);
                m.put("kind", "phone");
                m.put("port", CLIP_PORT);
                byte[] b = m.toString().getBytes(StandardCharsets.UTF_8);
                DatagramPacket pkt = new DatagramPacket(b, b.length, InetAddress.getByName("255.255.255.255"), DISC_PORT);
                s.send(pkt);
            } catch (Exception ignored) {
            } finally {
                if (s != null) s.close();
            }
            try { Thread.sleep(4000); } catch (InterruptedException ignored) {}
        }
    }

    void discoverLoop() {
        DatagramSocket s = null;
        try {
            s = new DatagramSocket(null);
            s.setReuseAddress(true);
            s.bind(new InetSocketAddress(DISC_PORT));
            byte[] buf = new byte[4096];
            while (running) {
                try {
                    DatagramPacket pkt = new DatagramPacket(buf, buf.length);
                    s.receive(pkt);
                    JSONObject m = new JSONObject(new String(pkt.getData(), 0, pkt.getLength(), StandardCharsets.UTF_8));
                    if (!MAGIC.equals(m.optString("magic"))) continue;
                    String id = m.optString("id");
                    if (id.isEmpty() || id.equals(deviceId)) continue;
                    Peer p;
                    synchronized (peers) {
                        p = peers.get(id);
                        if (p == null) {
                            p = new Peer();
                            p.id = id;
                            peers.put(id, p);
                        }
                        p.name = m.optString("name");
                        p.kind = m.optString("kind");
                        p.addr = pkt.getAddress().getHostAddress();
                        p.port = m.optInt("port", CLIP_PORT);
                        p.lastSeen = System.currentTimeMillis();
                        p.trusted = trusted.has(id);
                    }
                    Sender.cachePeer(prefs, p.id, p.name, p.addr, p.port);
                    final boolean isNew = p.lastSeen - System.currentTimeMillis() < 100;
                    if (isNew) ui.post(this::refreshUI);
                } catch (Exception ignored) {}
            }
        } catch (Exception ignored) {
        } finally {
            if (s != null) s.close();
        }
    }

    void serverLoop() {
        ServerSocket ss = null;
        try {
            ss = new ServerSocket(CLIP_PORT);
            while (running) {
                try {
                    Socket c = ss.accept();
                    new Thread(() -> handleConn(c)).start();
                } catch (Exception ignored) {}
            }
        } catch (Exception e) {
            ui.post(() -> new AlertDialog.Builder(this)
                    .setTitle("Problem")
                    .setMessage("Could not open the sync port. Close and reopen the app.")
                    .setPositiveButton("OK", null).show());
        } finally {
            if (ss != null) try { ss.close(); } catch (Exception ignored) {}
        }
    }

    void handleConn(Socket c) {
        try {
            c.setSoTimeout(8000);
            InputStream in = c.getInputStream();
            ByteArrayOutputStream head = new ByteArrayOutputStream();
            int matched = 0;
            int b;
            int total = 0;
            while ((b = in.read()) != -1) {
                head.write(b);
                total++;
                if (total > 16384) { c.close(); return; }
                if ((matched == 0 || matched == 2) && b == '\r') matched++;
                else if ((matched == 1 || matched == 3) && b == '\n') matched++;
                else matched = b == '\r' ? 1 : 0;
                if (matched == 4) break;
            }
            String headers = head.toString("ISO-8859-1");
            int len = 0;
            for (String line : headers.split("\r\n")) {
                if (line.toLowerCase(Locale.US).startsWith("content-length:")) {
                    len = Integer.parseInt(line.substring(15).trim());
                }
            }
            if (!headers.startsWith("POST /clip") || len <= 0 || len > MAX_CLIP + 8192) {
                respond(c, 400);
                return;
            }
            byte[] body = new byte[len];
            int read = 0;
            while (read < len) {
                int r = in.read(body, read, len - read);
                if (r == -1) break;
                read += r;
            }
            JSONObject m = new JSONObject(new String(body, 0, read, StandardCharsets.UTF_8));
            if (!MAGIC.equals(m.optString("magic"))) { respond(c, 400); return; }
            String sender = m.optString("id");
            String text = m.optString("text");
            if (sender.isEmpty() || text.isEmpty()) { respond(c, 400); return; }
            if (!trusted.has(sender)) {
                respond(c, 403);
                return;
            }
            if (text.length() > MAX_CLIP) { respond(c, 413); return; }
            String from = trusted.optString(sender, "Device");
            setClipboard(text);
            addHistory(text, from);
            ui.post(() -> {
                refreshUI();
                toast("Text received from " + from + " 📋");
            });
            respond(c, 200);
        } catch (Exception e) {
            try { respond(c, 400); } catch (Exception ignored) {}
        }
    }

    void respond(Socket c, int code) throws Exception {
        String msg = code == 200 ? "OK" : "ERR";
        String r = "HTTP/1.1 " + code + " " + msg + "\r\nContent-Length: 0\r\nConnection: close\r\n\r\n";
        OutputStream o = c.getOutputStream();
        o.write(r.getBytes(StandardCharsets.ISO_8859_1));
        o.flush();
        c.close();
    }

    void broadcast(String text) {
        new Thread(() -> {
            java.util.List<Peer> targets = new java.util.ArrayList<>();
            synchronized (peers) {
                for (Peer p : peers.values()) {
                    if (p.trusted && System.currentTimeMillis() - p.lastSeen < 25000) targets.add(p);
                }
            }
            for (Peer p : targets) {
                try {
                    JSONObject m = new JSONObject();
                    m.put("magic", MAGIC);
                    m.put("id", deviceId);
                    m.put("clip", System.nanoTime() + "");
                    m.put("text", text);
                    m.put("ts", System.currentTimeMillis());
                    byte[] b = m.toString().getBytes(StandardCharsets.UTF_8);
                    Socket s = new Socket();
                    s.connect(new InetSocketAddress(p.addr, p.port), 4000);
                    OutputStream o = s.getOutputStream();
                    String h = "POST /clip HTTP/1.1\r\nHost: " + p.addr + "\r\nContent-Type: application/json\r\nContent-Length: " + b.length + "\r\nConnection: close\r\n\r\n";
                    o.write(h.getBytes(StandardCharsets.ISO_8859_1));
                    o.write(b);
                    o.flush();
                    InputStream in = s.getInputStream();
                    while (in.read() != -1) { /* drain */ }
                    s.close();
                } catch (Exception ignored) {}
            }
        }, "send").start();
    }

    // ---------------- update check ----------------

    static boolean newer(String a, String b) {
        String[] x = a.split("\\."), y = b.split("\\.");
        for (int i = 0; i < 3; i++) {
            int p = 0, q = 0;
            try { if (i < x.length) p = Integer.parseInt(x[i].trim()); } catch (Exception ignored) {}
            try { if (i < y.length) q = Integer.parseInt(y[i].trim()); } catch (Exception ignored) {}
            if (p != q) return p > q;
        }
        return false;
    }

    void requestTile() {
        if (android.os.Build.VERSION.SDK_INT >= 33) {
            try {
                android.app.StatusBarManager sbm = getSystemService(android.app.StatusBarManager.class);
                if (sbm == null) { toast("Open the shade, tap the pencil, drag M Clipboard in"); return; }
                sbm.requestAddTileService(
                        new android.content.ComponentName(this, ClipTileService.class),
                        "M Clipboard",
                        android.graphics.drawable.Icon.createWithResource(this, R.drawable.tile_icon),
                        getMainExecutor(),
                        (result) -> {
                            boolean added = result == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ADDED
                                    || result == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ALREADY_ADDED;
                            toast(added ? "Tile added \u2713" : "Tile not added. You can add it from the shade's edit screen.");
                        });
            } catch (Exception e) {
                toast("Open the shade, tap the pencil, drag M Clipboard in");
            }
        } else {
            toast("Open the shade, tap the pencil, drag M Clipboard in");
        }
    }

    void checkUpdate() { doCheck(true); }

    void doCheck(final boolean manual) {
        final AlertDialog d;
        if (manual) {
            ProgressBar pb = new ProgressBar(this);
            d = new AlertDialog.Builder(this).setView(pb).setCancelable(true).create();
            d.show();
        } else d = null;
        new Thread(() -> {
            String latest = null, apk = null;
            try {
                HttpsURLConnection c = (HttpsURLConnection) new URL("https://api.github.com/repos/pcpulse-app/m-clipboard/releases/latest").openConnection();
                c.setConnectTimeout(8000);
                c.setReadTimeout(8000);
                c.setRequestProperty("User-Agent", "mclipboard");
                if (c.getResponseCode() == 200) {
                    ByteArrayOutputStream bos = new ByteArrayOutputStream();
                    InputStream in = c.getInputStream();
                    byte[] buf = new byte[8192];
                    int r;
                    while ((r = in.read(buf)) != -1) bos.write(buf, 0, r);
                    JSONObject j = new JSONObject(bos.toString("UTF-8"));
                    latest = j.optString("tag_name").replace("v", "");
                    JSONArray as = j.optJSONArray("assets");
                    if (as != null) for (int i = 0; i < as.length(); i++) {
                        JSONObject o = as.getJSONObject(i);
                        if (o.optString("name").toLowerCase(Locale.US).endsWith(".apk")) apk = o.optString("browser_download_url");
                    }
                }
            } catch (Exception ignored) {}
            final String fLatest = latest, fApk = apk;
            ui.post(() -> {
                if (d != null) d.dismiss();
                if (fLatest == null) {
                    if (manual) new AlertDialog.Builder(this).setMessage("Could not reach GitHub. (Sync itself does not need internet)").setPositiveButton("OK", null).show();
                } else if (newer(fLatest, VERSION) && fApk != null) {
                    new AlertDialog.Builder(this)
                            .setTitle("New version v" + fLatest)
                            .setMessage("It will download and open the installer.")
                            .setPositiveButton("Update Now", (x, y) -> downloadAndInstall(fApk))
                            .setNegativeButton("Later", null).show();
                } else if (manual) {
                    new AlertDialog.Builder(this).setMessage("You are up to date ✓").setPositiveButton("OK", null).show();
                }
            });
        }, "update").start();
    }

    void downloadAndInstall(final String url) {
        final ProgressBar pb = new ProgressBar(this);
        final AlertDialog d = new AlertDialog.Builder(this).setTitle("Downloading update...").setView(pb).setCancelable(false).create();
        d.show();
        new Thread(() -> {
            boolean ok = false;
            try {
                java.io.File f = new java.io.File(getCacheDir(), "update.apk");
                HttpsURLConnection c = (HttpsURLConnection) new URL(url).openConnection();
                c.setInstanceFollowRedirects(true);
                c.setConnectTimeout(10000);
                c.setReadTimeout(30000);
                c.setRequestProperty("User-Agent", "mclipboard");
                int code = c.getResponseCode();
                if (code == 200) {
                    InputStream in = c.getInputStream();
                    java.io.FileOutputStream out = new java.io.FileOutputStream(f);
                    byte[] buf = new byte[16384];
                    int r;
                    long total = 0;
                    while ((r = in.read(buf)) != -1) { out.write(buf, 0, r); total += r; }
                    out.close();
                    ok = total > 10000;
                }
            } catch (Exception ignored) {}
            final boolean fok = ok;
            ui.post(() -> {
                d.dismiss();
                if (!fok) {
                    new AlertDialog.Builder(this).setMessage("Download failed. Try again.").setPositiveButton("OK", null).show();
                    return;
                }
                try {
                    if (android.os.Build.VERSION.SDK_INT >= 26 && !getPackageManager().canRequestPackageInstalls()) {
                        Toast.makeText(this, "Allow \"Install unknown apps\" for this app, then come back", Toast.LENGTH_LONG).show();
                        startActivity(new Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + getPackageName())));
                        return;
                    }
                    Intent i = new Intent(Intent.ACTION_VIEW);
                    i.setDataAndType(Uri.parse("content://com.mdibrahim.mclipboard.apk/update.apk"), "application/vnd.android.package-archive");
                    i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
                    startActivity(i);
                } catch (Exception e) {
                    new AlertDialog.Builder(this).setMessage("Could not open the installer: " + e.getMessage()).setPositiveButton("OK", null).show();
                }
            });
        }, "download").start();
    }
}
