package com.mdibrahim.mclipboard;

import android.content.Context;
import android.content.SharedPreferences;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Iterator;
import java.util.List;

/** Sends clipboard text to paired devices while the main screen is not open.
 *  Same wire protocol as MainActivity: UDP announce on 47832, HTTP POST /clip on 47831. */
final class Sender {
    static final int CLIP_PORT = 47831;
    static final int DISC_PORT = 47832;
    static final String MAGIC = "mclip1";
    static final int MAX_CLIP = 512 * 1024;

    private Sender() {}

    static class Target {
        String id, name, addr;
        int port = CLIP_PORT;
    }

    /** Sends text to every paired device it can reach. Returns the line to show the user. */
    static String send(Context ctx, String text) {
        SharedPreferences prefs = ctx.getSharedPreferences("mclip", Context.MODE_PRIVATE);
        String myId = prefs.getString("id", "");
        String myName = prefs.getString("name", android.os.Build.MODEL);
        JSONObject trusted;
        try { trusted = new JSONObject(prefs.getString("trusted", "{}")); }
        catch (Exception e) { trusted = new JSONObject(); }
        if (trusted.length() == 0) return "No PC paired yet. Open M Clipboard and trust your PC once.";

        int ok = 0;
        String okName = "";
        List<Target> cached = cachedTargets(prefs, trusted);
        for (Target t : cached) {
            if (post(t, myId, text) == 200) { ok++; okName = t.name; }
        }
        if (ok == 0) {
            for (Target t : discover(prefs, myId, myName, trusted, 2400)) {
                if (post(t, myId, text) == 200) { ok++; okName = t.name; }
            }
        }
        if (ok == 1) return "Sent to " + okName + " \u2713";
        if (ok > 1) return "Sent to " + ok + " devices \u2713";
        return "PC not reachable. Open M Clipboard on the PC and keep both on the same Wi-Fi.";
    }

    /** Remembers where a device was last seen so the tile can send without searching first. */
    static void cachePeer(SharedPreferences prefs, String id, String name, String addr, int port) {
        if (id == null || addr == null || addr.isEmpty()) return;
        try {
            JSONObject cache = new JSONObject(prefs.getString("peercache", "{}"));
            JSONObject e = cache.optJSONObject(id);
            long now = System.currentTimeMillis();
            if (e != null && addr.equals(e.optString("addr")) && port == e.optInt("port")
                    && name != null && name.equals(e.optString("name")) && now - e.optLong("ts") < 60000) return;
            JSONObject n = new JSONObject();
            n.put("name", name == null ? "Device" : name);
            n.put("addr", addr);
            n.put("port", port);
            n.put("ts", now);
            cache.put(id, n);
            prefs.edit().putString("peercache", cache.toString()).apply();
        } catch (Exception ignored) {}
    }

    static List<Target> cachedTargets(SharedPreferences prefs, JSONObject trusted) {
        List<Target> out = new ArrayList<>();
        try {
            JSONObject cache = new JSONObject(prefs.getString("peercache", "{}"));
            for (Iterator<String> it = trusted.keys(); it.hasNext(); ) {
                String id = it.next();
                JSONObject e = cache.optJSONObject(id);
                if (e == null) continue;
                String addr = e.optString("addr");
                if (addr.isEmpty()) continue;
                Target t = new Target();
                t.id = id;
                t.name = trusted.optString(id, e.optString("name", "PC"));
                t.addr = addr;
                t.port = e.optInt("port", CLIP_PORT);
                out.add(t);
            }
        } catch (Exception ignored) {}
        return out;
    }

    /** Announces itself on the LAN and listens briefly for paired devices that answer. */
    static List<Target> discover(SharedPreferences prefs, String myId, String myName, JSONObject trusted, int waitMs) {
        List<Target> out = new ArrayList<>();
        DatagramSocket s = null;
        try {
            s = new DatagramSocket(null);
            s.setReuseAddress(true);
            s.bind(new InetSocketAddress(DISC_PORT));
            s.setBroadcast(true);
            JSONObject m = new JSONObject();
            m.put("magic", MAGIC);
            m.put("id", myId);
            m.put("name", myName);
            m.put("kind", "phone");
            m.put("port", CLIP_PORT);
            byte[] b = m.toString().getBytes(StandardCharsets.UTF_8);
            s.send(new DatagramPacket(b, b.length, InetAddress.getByName("255.255.255.255"), DISC_PORT));
            s.setSoTimeout(300);
            byte[] buf = new byte[4096];
            long end = System.currentTimeMillis() + waitMs;
            while (System.currentTimeMillis() < end) {
                try {
                    DatagramPacket in = new DatagramPacket(buf, buf.length);
                    s.receive(in);
                    JSONObject r = new JSONObject(new String(in.getData(), 0, in.getLength(), StandardCharsets.UTF_8));
                    if (!MAGIC.equals(r.optString("magic"))) continue;
                    String id = r.optString("id");
                    if (id.isEmpty() || id.equals(myId) || !trusted.has(id)) continue;
                    boolean dup = false;
                    for (Target x : out) if (x.id.equals(id)) dup = true;
                    if (dup) continue;
                    Target t = new Target();
                    t.id = id;
                    t.name = trusted.optString(id, r.optString("name", "PC"));
                    t.addr = in.getAddress().getHostAddress();
                    t.port = r.optInt("port", CLIP_PORT);
                    out.add(t);
                    cachePeer(prefs, t.id, t.name, t.addr, t.port);
                } catch (java.net.SocketTimeoutException te) {
                    // keep listening until the window closes
                }
            }
        } catch (Exception ignored) {
        } finally {
            if (s != null) try { s.close(); } catch (Exception ignored) {}
        }
        return out;
    }

    /** One POST /clip. Returns the HTTP status, or 0 when the device could not be reached. */
    static int post(Target t, String myId, String text) {
        Socket s = null;
        try {
            JSONObject m = new JSONObject();
            m.put("magic", MAGIC);
            m.put("id", myId);
            m.put("clip", System.nanoTime() + "");
            m.put("text", text);
            m.put("ts", System.currentTimeMillis());
            byte[] b = m.toString().getBytes(StandardCharsets.UTF_8);
            s = new Socket();
            s.connect(new InetSocketAddress(t.addr, t.port), 2500);
            s.setSoTimeout(3500);
            OutputStream o = s.getOutputStream();
            String h = "POST /clip HTTP/1.1\r\nHost: " + t.addr + "\r\nContent-Type: application/json\r\nContent-Length: "
                    + b.length + "\r\nConnection: close\r\n\r\n";
            o.write(h.getBytes(StandardCharsets.ISO_8859_1));
            o.write(b);
            o.flush();
            InputStream in = s.getInputStream();
            ByteArrayOutputStream resp = new ByteArrayOutputStream();
            byte[] buf = new byte[512];
            int r;
            while ((r = in.read(buf)) != -1) {
                resp.write(buf, 0, r);
                if (resp.size() > 4096) break;
            }
            String line = resp.toString("ISO-8859-1");
            int sp = line.indexOf(' ');
            if (line.startsWith("HTTP/") && sp > 0 && line.length() >= sp + 4) {
                try { return Integer.parseInt(line.substring(sp + 1, sp + 4)); } catch (Exception ignored) {}
            }
            return 200;
        } catch (Exception e) {
            return 0;
        } finally {
            if (s != null) try { s.close(); } catch (Exception ignored) {}
        }
    }
}
