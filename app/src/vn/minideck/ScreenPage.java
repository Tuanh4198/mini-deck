package vn.minideck;

import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.media.MediaCodec;
import android.media.MediaFormat;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import org.json.JSONObject;

import java.io.DataInputStream;
import java.net.HttpURLConnection;
import java.util.concurrent.ExecutorService;

/**
 * "Màn hình phụ": the PC's virtual monitor, decoded by the phone's hardware H.264 decoder.
 * Streams only while this page is on screen; the monitor itself is switched on/off here.
 */
final class ScreenPage {
    /** What the page needs from the activity: the selected PC and a way to sign requests. */
    interface Link {
        String base();
        String phoneId();
        String key();
        long clockOffset();
    }

    private static final int ACCENT = 0xFF22D3EE, MUTED = 0xFF6B7A90, CARD = 0xFF111723;
    private static final int READ_TIMEOUT_MS = 6000, RETRY_MS = 1500, MAX_AU = 8 << 20;
    private final Context ctx;
    private final float density;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final ExecutorService io;
    private final Link link;
    final FrameLayout view;
    private final AspectBox box;
    private final SurfaceView surface;
    private final LinearLayout offPanel;
    private final TextView status, offButton, hint;
    private volatile boolean shown, on, surfaceReady;
    private volatile HttpURLConnection conn;
    private volatile Thread reader;
    private volatile int generation;

    ScreenPage(Context ctx, ExecutorService io, Link link) {
        this.ctx = ctx;
        this.io = io;
        this.link = link;
        density = ctx.getResources().getDisplayMetrics().density;
        view = new FrameLayout(ctx);

        box = new AspectBox(ctx);
        surface = new SurfaceView(ctx);
        surface.getHolder().addCallback(new SurfaceHolder.Callback() {
            @Override public void surfaceCreated(SurfaceHolder h) { surfaceReady = true; restart(); }
            @Override public void surfaceChanged(SurfaceHolder h, int f, int w, int hh) { }
            @Override public void surfaceDestroyed(SurfaceHolder h) { surfaceReady = false; stopStream(); }
        });
        box.addView(surface, new FrameLayout.LayoutParams(-1, -1));
        view.addView(box, new FrameLayout.LayoutParams(-1, -1, Gravity.CENTER));

        offPanel = new LinearLayout(ctx);
        offPanel.setOrientation(LinearLayout.VERTICAL);
        offPanel.setGravity(Gravity.CENTER);
        TextView title = text("MÀN HÌNH PHỤ", 16, mix(ACCENT, 0.45f), true);
        title.setTypeface(Typeface.create(Typeface.MONOSPACE, Typeface.BOLD));
        title.setLetterSpacing(0.2f);
        title.setShadowLayer(dp(8), 0, 0, ACCENT);
        hint = text("Bật lên rồi kéo cửa sổ bất kỳ sang bên phải màn hình laptop", 12, MUTED, false);
        hint.setPadding(0, dp(8), 0, dp(18));
        offButton = text("BẬT MÀN HÌNH PHỤ", 14, Color.WHITE, true);
        offButton.setTypeface(Typeface.create(Typeface.MONOSPACE, Typeface.BOLD));
        offButton.setPadding(dp(26), dp(14), dp(26), dp(14));
        GradientDrawable b = new GradientDrawable();
        b.setCornerRadius(dp(12));
        b.setColor(0x3322D3EE);
        b.setStroke(dp(2), ACCENT);
        offButton.setBackground(b);
        offButton.setOnClickListener(v -> switchOn(true));
        offPanel.addView(title);
        offPanel.addView(hint);
        offPanel.addView(offButton, new LinearLayout.LayoutParams(-2, -2));
        view.addView(offPanel, new FrameLayout.LayoutParams(-1, -1));

        status = text("", 11, Color.WHITE, true);
        status.setPadding(dp(10), dp(4), dp(10), dp(4));
        GradientDrawable sb = new GradientDrawable();
        sb.setCornerRadius(dp(10));
        sb.setColor(0xAA0A0E14);
        status.setBackground(sb);
        status.setOnClickListener(v -> switchOn(false));
        FrameLayout.LayoutParams sl = new FrameLayout.LayoutParams(-2, -2, Gravity.TOP | Gravity.START);
        sl.setMargins(dp(8), dp(8), 0, 0);
        view.addView(status, sl);
        showOff(true, "");
    }

    View detached() {
        if (view.getParent() instanceof android.view.ViewGroup) ((android.view.ViewGroup) view.getParent()).removeView(view);
        return view;
    }

    /** The pager landed on / left this page. */
    void setShown(boolean s) {
        if (s == shown) return;
        shown = s;
        if (!s) { stopStream(); return; }
        io.execute(() -> {
            String body = DeckNet.call(link.base(), "GET", "/screen/state", null, link.phoneId(), link.key(), link.clockOffset());
            boolean installed = false, isOn = false;
            try {
                JSONObject j = new JSONObject(body);
                installed = j.optBoolean("installed");
                isOn = j.optBoolean("on");
            } catch (Exception ignored) {
                // old deck-server or offline: shown as not available
            }
            final boolean inst = installed, o = isOn;
            main.post(() -> {
                on = o;
                if (!inst) showOff(false, "Máy này chưa cài driver màn hình ảo");
                else if (o) { showOff(false, null); restart(); }
                else showOff(true, "");
            });
        });
    }

    private void switchOn(boolean want) {
        status.setText(want ? "đang bật…" : "đang tắt…");
        io.execute(() -> {
            String r = DeckNet.call(link.base(), "POST", want ? "/screen/on" : "/screen/off", null,
                    link.phoneId(), link.key(), link.clockOffset());
            main.post(() -> {
                if (r == null) { status.setText("không " + (want ? "bật" : "tắt") + " được"); return; }
                on = want;
                if (want) { showOff(false, null); restart(); }
                else { stopStream(); showOff(true, ""); }
            });
        });
    }

    private void showOff(boolean canTurnOn, String msg) {
        boolean off = canTurnOn || msg != null;
        offPanel.setVisibility(off ? View.VISIBLE : View.GONE);
        box.setVisibility(off ? View.INVISIBLE : View.VISIBLE);
        offButton.setVisibility(canTurnOn ? View.VISIBLE : View.GONE);
        if (msg != null && !msg.isEmpty()) hint.setText(msg);
        status.setVisibility(off ? View.GONE : View.VISIBLE);
        if (!off) status.setText("● TẮT MÀN HÌNH PHỤ");
    }

    private void restart() {
        stopStream();
        if (!shown || !on || !surfaceReady) return;
        int gen = ++generation;
        Thread t = new Thread(() -> run(gen), "screen");
        reader = t;
        t.start();
    }

    private void stopStream() {
        generation++;
        HttpURLConnection c = conn;
        if (c != null) c.disconnect(); // unblocks the reader
        conn = null;
    }

    /** One connection: header, then access units into the decoder until it fails or is stopped. */
    private void run(int gen) {
        MediaCodec codec = null;
        Thread drain = null;
        final java.util.concurrent.atomic.AtomicBoolean done = new java.util.concurrent.atomic.AtomicBoolean();
        HttpURLConnection c = null;
        try {
            c = DeckNet.openStream(link.base(), "/screen/stream", link.phoneId(), link.key(),
                    link.clockOffset(), READ_TIMEOUT_MS);
            if (c == null) throw new java.io.IOException("stream refused"); // retried below
            if (gen != generation) return;
            conn = c;
            DataInputStream in = new DataInputStream(new java.io.BufferedInputStream(c.getInputStream(), 64 << 10));
            int w = in.readInt(), h = in.readInt();
            main.post(() -> box.setAspect(w, h));
            codec = MediaCodec.createDecoderByType("video/avc");
            MediaFormat f = MediaFormat.createVideoFormat("video/avc", w, h);
            codec.configure(f, surface.getHolder().getSurface(), null, 0);
            codec.start();
            // Show each frame the moment it is decoded, not when the next packet arrives: otherwise
            // the last frame (e.g. where the pointer stopped) would sit in the decoder.
            final MediaCodec dec = codec;
            final HttpURLConnection mine = c;
            drain = new Thread(() -> {
                MediaCodec.BufferInfo out = new MediaCodec.BufferInfo();
                try {
                    while (!done.get()) {
                        int o = dec.dequeueOutputBuffer(out, 20_000);
                        if (o >= 0) dec.releaseOutputBuffer(o, true);
                    }
                } catch (Exception e) {
                    // codec or surface failed: drop the connection so the reader ends and retries
                    if (!done.get()) mine.disconnect();
                }
            }, "screen-drain");
            drain.start();
            byte[] buf = new byte[256 << 10];
            long pts = 0;
            while (gen == generation) {
                int n = in.readInt();
                if (n == 0) continue; // keep-alive
                if (n < 0 || n > MAX_AU) break;
                if (n > buf.length) buf = new byte[n];
                in.readFully(buf, 0, n);
                int idx = codec.dequeueInputBuffer(200_000);
                if (idx >= 0) {
                    java.nio.ByteBuffer ib = codec.getInputBuffer(idx);
                    ib.clear();
                    ib.put(buf, 0, n);
                    codec.queueInputBuffer(idx, 0, n, pts, 0);
                    pts += 33_333;
                }
            }
        } catch (Exception ignored) {
            // dropped connection, server restart or size change: retried below
        } finally {
            done.set(true);
            if (drain != null) { try { drain.join(200); } catch (InterruptedException ignored) { } }
            if (codec != null) { try { codec.stop(); } catch (Exception ignored) { } codec.release(); }
            if (c != null) c.disconnect(); // only this run's connection: a newer run owns `conn`
            if (conn == c) conn = null;
        }
        if (gen == generation) main.postDelayed(() -> { if (gen == generation) restart(); }, RETRY_MS);
    }

    /** Keeps the video at the PC screen's aspect ratio, centred, letterboxed in black. */
    private static final class AspectBox extends FrameLayout {
        private float aspect = 1560f / 720f;

        AspectBox(Context c) { super(c); setBackgroundColor(Color.BLACK); }

        void setAspect(int w, int h) {
            if (h > 0) { aspect = w / (float) h; requestLayout(); }
        }

        @Override protected void onMeasure(int ws, int hs) {
            int w = MeasureSpec.getSize(ws), h = MeasureSpec.getSize(hs);
            if (w / (float) h > aspect) w = Math.round(h * aspect); else h = Math.round(w / aspect);
            super.onMeasure(MeasureSpec.makeMeasureSpec(w, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(h, MeasureSpec.EXACTLY));
        }
    }

    private TextView text(String s, int sp, int color, boolean mono) {
        TextView t = new TextView(ctx);
        t.setText(s);
        t.setTextSize(sp);
        t.setTextColor(color);
        t.setGravity(Gravity.CENTER);
        if (mono) t.setTypeface(Typeface.MONOSPACE);
        return t;
    }

    private static int mix(int c, float k) {
        int r = Color.red(c), g = Color.green(c), b = Color.blue(c);
        return Color.rgb(r + (int) ((255 - r) * k), g + (int) ((255 - g) * k), b + (int) ((255 - b) * k));
    }

    private int dp(int v) { return Math.round(v * density); }
}
