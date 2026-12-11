package vn.minideck;

import android.content.Context;
import android.net.wifi.WifiManager;

import org.json.JSONObject;

import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.util.HashMap;
import java.util.Map;

/** Listens for PC beacons on the LAN; only paired pcIds are ever used (see MainActivity). */
final class Discovery {
    static final class Seen {
        final String base;
        final long clockOffset, at;

        Seen(String base, long clockOffset, long at) {
            this.base = base; this.clockOffset = clockOffset; this.at = at;
        }
    }

    private static final int PORT = 8766;
    private static final long STALE_MS = 10_000;
    private final Map<String, Seen> seen = new HashMap<>();
    private WifiManager.MulticastLock lock;

    void start(Context ctx) {
        WifiManager wifi = (WifiManager) ctx.getApplicationContext().getSystemService(Context.WIFI_SERVICE);
        if (wifi != null) {
            lock = wifi.createMulticastLock("deck");
            lock.setReferenceCounted(false);
            lock.acquire();
        }
        Thread t = new Thread(this::listen, "deck-discovery");
        t.setDaemon(true);
        t.start();
    }

    private void listen() {
        byte[] buf = new byte[1024];
        while (true) {
            try (DatagramSocket sock = new DatagramSocket(PORT)) {
                sock.setBroadcast(true);
                while (true) {
                    DatagramPacket pkt = new DatagramPacket(buf, buf.length);
                    sock.receive(pkt);
                    handle(pkt);
                }
            } catch (Exception e) {
                try { Thread.sleep(3000); } catch (InterruptedException ie) { return; }
            }
        }
    }

    private void handle(DatagramPacket pkt) {
        try {
            JSONObject o = new JSONObject(new String(pkt.getData(), 0, pkt.getLength(), "UTF-8"));
            if (o.optInt("deck") != 1) return;
            String base = "http://" + pkt.getAddress().getHostAddress() + ":" + o.getInt("port");
            long now = System.currentTimeMillis();
            synchronized (seen) {
                seen.put(o.getString("pcId"), new Seen(base, o.optLong("now", now) - now, now));
            }
        } catch (Exception ignored) {
            // not a deck beacon
        }
    }

    /** Where a PC was last heard on Wi-Fi, or null if not heard recently. */
    Seen find(String pcId) {
        synchronized (seen) {
            Seen s = seen.get(pcId);
            return s != null && System.currentTimeMillis() - s.at < STALE_MS ? s : null;
        }
    }
}
