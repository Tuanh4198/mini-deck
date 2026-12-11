package vn.minideck;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.security.SecureRandom;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;

/** HTTP to a deck server; every request carries an HMAC signature the server checks on Wi-Fi. */
final class DeckNet {
    static final String USB_BASE = "http://localhost:8765";
    private static final SecureRandom RANDOM = new SecureRandom();

    private DeckNet() {}

    /** Body for success (may be ""), null on any failure. key/phoneId null = unsigned (USB pairing). */
    static String call(String base, String method, String path, String body,
                       String phoneId, String keyHex, long clockOffset) {
        return call(base, method, path, body, phoneId, keyHex, clockOffset, null);
    }

    /**
     * cache (optional) = {etag, body} of the last reply: sent as If-None-Match, and on 304 the
     * cached body is returned; on 200 it is replaced with the new etag and body.
     */
    static String call(String base, String method, String path, String body,
                       String phoneId, String keyHex, long clockOffset, String[] cache) {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(base + path).openConnection();
            c.setRequestMethod(method);
            c.setConnectTimeout(1500);
            c.setReadTimeout(path.startsWith("/clean") ? 60000 : 3000); // a clean may delete thousands of files
            if (keyHex != null) {
                String ts = Long.toString(System.currentTimeMillis() + clockOffset);
                String nonce = hex(randomBytes(16));
                c.setRequestProperty("X-Deck-Phone", phoneId);
                c.setRequestProperty("X-Deck-Ts", ts);
                c.setRequestProperty("X-Deck-Nonce", nonce);
                c.setRequestProperty("X-Deck-Sig", sign(keyHex, method + "\n" + path + "\n" + ts + "\n" + nonce));
            }
            if (body != null) {
                c.setDoOutput(true);
                c.setRequestProperty("Content-Type", "application/json");
                try (OutputStream out = c.getOutputStream()) { out.write(body.getBytes("UTF-8")); }
            }
            if (cache != null && cache[0] != null) c.setRequestProperty("If-None-Match", cache[0]);
            int code = c.getResponseCode();
            if (code == HttpURLConnection.HTTP_NOT_MODIFIED && cache != null) return cache[1];
            if (code / 100 != 2) return null;
            try (InputStream in = c.getInputStream(); ByteArrayOutputStream out = new ByteArrayOutputStream()) {
                byte[] buf = new byte[4096];
                for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                String res = out.toString("UTF-8");
                if (cache != null) { cache[0] = c.getHeaderField("ETag"); cache[1] = res; }
                return res;
            }
        } catch (Exception e) {
            return null;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    /**
     * Opens a signed GET for a long-lived stream (the screen); the caller reads and disconnects.
     * readTimeoutMs bounds silence between packets (the server sends keep-alives).
     */
    static HttpURLConnection openStream(String base, String path, String phoneId, String keyHex,
                                        long clockOffset, int readTimeoutMs) throws Exception {
        HttpURLConnection c = (HttpURLConnection) new URL(base + path).openConnection();
        c.setConnectTimeout(3000);
        c.setReadTimeout(readTimeoutMs);
        String ts = Long.toString(System.currentTimeMillis() + clockOffset);
        String nonce = hex(randomBytes(16));
        c.setRequestProperty("X-Deck-Phone", phoneId);
        c.setRequestProperty("X-Deck-Ts", ts);
        c.setRequestProperty("X-Deck-Nonce", nonce);
        c.setRequestProperty("X-Deck-Sig", sign(keyHex, "GET\n" + path + "\n" + ts + "\n" + nonce));
        if (c.getResponseCode() != 200) { c.disconnect(); return null; }
        return c;
    }

    private static String sign(String keyHex, String msg) throws Exception {
        Mac mac = Mac.getInstance("HmacSHA256");
        mac.init(new SecretKeySpec(unhex(keyHex), "HmacSHA256"));
        return hex(mac.doFinal(msg.getBytes("UTF-8")));
    }

    private static byte[] randomBytes(int n) {
        byte[] b = new byte[n];
        RANDOM.nextBytes(b);
        return b;
    }

    private static String hex(byte[] b) {
        StringBuilder sb = new StringBuilder(b.length * 2);
        for (byte x : b) sb.append(String.format("%02x", x));
        return sb.toString();
    }

    private static byte[] unhex(String s) {
        byte[] out = new byte[s.length() / 2];
        for (int i = 0; i < out.length; i++) out[i] = (byte) Integer.parseInt(s.substring(2 * i, 2 * i + 2), 16);
        return out;
    }
}
