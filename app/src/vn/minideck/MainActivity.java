package vn.minideck;

import android.app.Activity;
import android.app.AlertDialog;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.GridLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Full-screen launcher. Pairs with a PC once over USB, then finds every paired PC over USB or Wi-Fi
 * (LAN beacons) and draws the selected PC's grouped buttons natively.
 */
public class MainActivity extends Activity {
    private static final long POLL_MS = 3000, FLASH_MS = 1800;
    private static final int COLUMNS = 6;
    private static final int BG = 0xFF0A0E14, CARD = 0xFF111723, MUTED = 0xFF6B7A90;
    private static final int USB = 0xFF34D399, WIFI = 0xFF60A5FA, ERR = 0xFFF87171;

    /** A paired PC that is reachable right now. */
    private static final class Online {
        final DeckStore.Pc pc;
        final String base;
        final boolean usb;
        final long clockOffset;

        Online(DeckStore.Pc pc, String base, boolean usb, long clockOffset) {
            this.pc = pc; this.base = base; this.usb = usb; this.clockOffset = clockOffset;
        }
    }

    private final Handler main = new Handler(Looper.getMainLooper());
    private final ExecutorService io = Executors.newSingleThreadExecutor();
    /** Button presses get their own thread so they never wait behind the connection poll. */
    private final ExecutorService press = Executors.newCachedThreadPool();
    private final Discovery discovery = new Discovery();
    private DeckStore store;

    private LinearLayout pages, tabs, pageDots;
    private HorizontalScrollView tabBar, pager;
    private int page;
    private TextView offTitle, offDetail;
    private View deck, offline;
    private GradientDrawable dotShape;
    private volatile String selectedId;
    private volatile List<Online> online = new ArrayList<>();
    private String lastRender = "";

    /** One button outline that "breathes"; phases are staggered so a soft wave runs across the grid. */
    private static final class Glow {
        final GlowBorder bg;
        final float phase;
        boolean held;

        Glow(GlowBorder bg, float phase) { this.bg = bg; this.phase = phase; }
    }

    private static final long GLOW_PERIOD_MS = 3200;
    private static final long SPIN_PERIOD_MS = 4000; // every streak on the page turns together, one lap per 4 s
    private static final float WAVE_SPAN = 0.5f;     // brightness wave crosses the 6 columns in half a breath
    private final List<Glow> glows = new ArrayList<>();
    /** Colour of each page's first group: the active page dot glows in it. */
    private final List<Integer> pageAccents = new ArrayList<>();
    /** Per PC: {etag, body} of the last button list, so an unchanged list is not downloaded again. */
    private final java.util.Map<String, String[]> buttonsCache = new java.util.HashMap<>();

    // ---- "Máy tính" page: live numbers, asked for only while that page is on screen ----
    private static final long STATS_MS = 2000;
    private static final int STATS_ACCENT = 0xFF22D3EE;
    private int statsPage = -1, screenIdx = -1;
    private ScreenPage screenPage;
    private Online current;
    private boolean resumed;
    private static final long WEATHER_MS = 30 * 60 * 1000, WEATHER_RETRY_MS = 60 * 1000;
    private InfoPage info;
    private TextView gpuVal, gpuSub;
    private LinearLayout gpuBar;
    private TextView cpuVal, cpuSub, ramVal, ramSub, batVal, batSub, netVal, netSub;
    private LinearLayout cpuBar, ramBar, batBar;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        store = new DeckStore(this);
        offline = buildOffline();
        deck = buildDeck();
        info = new InfoPage(this);
        screenPage = new ScreenPage(this, press, new ScreenPage.Link() {
            @Override public String base() { Online o = current; return o == null ? DeckNet.USB_BASE : o.base; }
            @Override public String phoneId() { return store.phoneId(); }
            @Override public String key() { Online o = current; return o == null ? null : o.pc.key; }
            @Override public long clockOffset() { Online o = current; return o == null ? 0 : o.clockOffset; }
        });
        setContentView(offline);
        discovery.start(this);
        startGlow();
        tick();
        pollStats();
        pollWeather();
    }

    // ---------- connection loop (background thread) ----------

    private final java.util.concurrent.atomic.AtomicBoolean refreshing = new java.util.concurrent.atomic.AtomicBoolean();
    private final java.util.concurrent.atomic.AtomicBoolean statsBusy = new java.util.concurrent.atomic.AtomicBoolean();
    private int misses; // consecutive failed /buttons reads while the deck is up
    private static final int MISSES_BEFORE_OFFLINE = 3;

    private void tick() {
        if (refreshing.compareAndSet(false, true)) {
            io.execute(() -> { try { refresh(); } finally { refreshing.set(false); } });
        }
        main.postDelayed(this::tick, POLL_MS);
    }

    private void refresh() {
        String usbPcId = pairOverUsb();
        List<Online> now = new ArrayList<>();
        for (DeckStore.Pc pc : store.pcs()) {
            if (pc.id.equals(usbPcId)) {
                now.add(new Online(pc, DeckNet.USB_BASE, true, 0));
                continue;
            }
            Discovery.Seen s = discovery.find(pc.id);
            if (s != null) {
                now.add(new Online(pc, s.base, false, s.clockOffset));
                continue;
            }
            Online direct = reachDirect(pc); // no cable, no LAN beacon: try Tailscale / known IPs
            if (direct != null) now.add(direct);
        }
        online = now;
        Online sel = pickSelected(now);
        String json = null;
        if (sel != null) {
            String[] cache = buttonsCache.get(sel.pc.id);
            if (cache == null) buttonsCache.put(sel.pc.id, cache = new String[2]);
            json = DeckNet.call(sel.base, "GET", "/buttons", null, store.phoneId(), sel.pc.key, sel.clockOffset, cache);
        }
        final String body = json;
        prepareImages(body);
        main.post(() -> render(now, sel, body));
    }

    /** Over USB: identify the PC, pair on first sight (key only ever crosses the cable). */
    private String pairOverUsb() {
        String info = DeckNet.call(DeckNet.USB_BASE, "GET", "/info", null, null, null, 0);
        if (info == null) return null;
        try {
            JSONObject i = new JSONObject(info);
            String pcId = i.getString("pcId");
            List<String> addrs = DeckStore.toList(i.optJSONArray("addrs"));
            DeckStore.Pc known = store.find(pcId);
            if (known != null) {
                if (!known.addrs.equals(addrs)) store.save(known.withAddrs(addrs)); // PC's IPs changed
                return pcId;
            }
            String body = new JSONObject().put("phoneId", store.phoneId()).put("name", Build.MODEL).toString();
            String res = DeckNet.call(DeckNet.USB_BASE, "POST", "/pair", body, null, null, 0);
            if (res == null) return null;
            JSONObject r = new JSONObject(res);
            store.save(new DeckStore.Pc(r.getString("pcId"), r.optString("name"), r.getString("key"),
                    System.currentTimeMillis(), DeckStore.toList(r.optJSONArray("addrs"))));
            selectedId = pcId;
            return pcId;
        } catch (Exception e) {
            return null;
        }
    }

    /** First remembered address that answers /time; also yields the clock offset for signing. */
    private Online reachDirect(DeckStore.Pc pc) {
        for (String base : pc.addrs) {
            long sent = System.currentTimeMillis();
            String t = DeckNet.call(base, "GET", "/time", null, null, null, 0);
            if (t == null) continue;
            try {
                long local = (sent + System.currentTimeMillis()) / 2;
                JSONObject r = new JSONObject(t);
                if (!pc.id.equals(r.optString("pcId"))) continue; // another PC now answers at this address
                return new Online(pc, base, false, r.getLong("now") - local);
            } catch (Exception ignored) {
                // malformed reply: try the next address
            }
        }
        return null;
    }

    /** Keep the current PC if still online, else the most recently used online PC. */
    private Online pickSelected(List<Online> list) {
        Online best = null;
        for (Online o : list) {
            if (o.pc.id.equals(selectedId)) return o;
            if (best == null || o.pc.lastUsed > best.pc.lastUsed) best = o;
        }
        if (best != null) selectedId = best.pc.id;
        return best;
    }

    // ---------- rendering (UI thread) ----------

    private void render(List<Online> list, Online sel, String json) {
        if (sel == null || json == null) {
            // one slow or dropped read must not tear down the deck (and the second-screen video)
            if (deck.getParent() != null && ++misses < MISSES_BEFORE_OFFLINE) {
                dotShape.setColor(0xFFEF4444);
                return;
            }
            lastRender = "";
            if (store.pcs().isEmpty()) {
                showOffline("CHƯA GHÉP ĐÔI", "cắm cáp USB vào máy tính đang chạy deck-server\nđể ghép đôi lần đầu");
            } else {
                showOffline("MẤT KẾT NỐI VỚI MÁY TÍNH",
                        "đang tìm " + store.pcs().size() + " máy đã ghép…\nUSB · Wi-Fi LAN");
            }
            return;
        }
        misses = 0;
        StringBuilder key = new StringBuilder(sel.pc.id).append(sel.usb).append(json);
        for (Online o : list) key.append('|').append(o.pc.id);
        dotShape.setColor(sel.usb ? USB : WIFI);
        if (key.toString().equals(lastRender)) return;
        lastRender = key.toString();

        renderTabs(list, sel);
        pages.removeAllViews();
        glows.clear();
        try {
            JSONArray groups = new JSONArray(json);
            java.util.TreeMap<Integer, LinearLayout> byPage = new java.util.TreeMap<>();
            java.util.TreeMap<Integer, Integer> firstColor = new java.util.TreeMap<>();
            for (int i = 0; i < groups.length(); i++) {
                JSONObject g = groups.getJSONObject(i);
                int p = g.optInt("page", 1);
                LinearLayout col = byPage.get(p);
                if (col == null) { col = newPage(); byPage.put(p, col); firstColor.put(p, parseColor(g.optString("color"), USB)); }
                addGroup(col, g, sel);
            }
            current = sel;
            LinearLayout infoCol = newPage();
            infoCol.setPadding(infoCol.getPaddingLeft(), dp(14), infoCol.getPaddingRight(), infoCol.getPaddingBottom());
            infoCol.addView(info.detached(), new LinearLayout.LayoutParams(-1, 0, 1f));
            byPage.put(Integer.MAX_VALUE - 2, infoCol);
            firstColor.put(Integer.MAX_VALUE - 2, 0xFF22D3EE);
            LinearLayout statsCol = newPage();
            addStatsPage(statsCol);
            byPage.put(Integer.MAX_VALUE - 1, statsCol);
            firstColor.put(Integer.MAX_VALUE - 1, STATS_ACCENT);
            LinearLayout screenCol = new LinearLayout(this); // edge to edge: the video uses the whole page
            screenCol.setPadding(0, 0, 0, dp(18));
            screenCol.addView(screenPage.detached(), new LinearLayout.LayoutParams(-1, -1));
            byPage.put(Integer.MAX_VALUE, screenCol);
            firstColor.put(Integer.MAX_VALUE, 0xFF22D3EE);
            statsPage = byPage.size() - 2;
            screenIdx = byPage.size() - 1;
            for (LinearLayout col : byPage.values()) {
                ScrollView sv = new ScrollView(this);
                sv.setVerticalScrollBarEnabled(false);
                sv.setFillViewport(true); // lets the "Máy tính" page stretch its rows to the full height
                sv.addView(col);
                pages.addView(sv, new LinearLayout.LayoutParams(pageWidth(), -1));
                sv.addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
                    @Override
                    public void onLayoutChange(View v, int l, int t, int r, int b, int ol, int ot, int or, int ob) {
                        if (sv.getHeight() > 0 && col.getHeight() > 0) {
                            sv.removeOnLayoutChangeListener(this);
                            sv.post(() -> fitPage(sv, col)); // post: do not change layout mid-layout
                        }
                    }
                });
            }
            pageAccents.clear();
            pageAccents.addAll(firstColor.values());
            page = Math.min(page, Math.max(0, byPage.size() - 1));
            renderPageDots();
            pager.post(() -> pager.scrollTo(pageLeft(), 0));
            setContentView(deck);
        } catch (Exception e) {
            showOffline("buttons.json LỖI", e.getMessage());
        }
    }

    private static final int MIN_BTN_DP = 54; // below this the icon and label no longer fit

    /** Shrinks a page's buttons just enough that the whole page fits without vertical scrolling. */
    private void fitPage(ScrollView sv, LinearLayout col) {
        int overflow = col.getHeight() - sv.getHeight();
        if (overflow <= 0) return;
        List<GridLayout> grids = new ArrayList<>();
        int rows = 0;
        for (int i = 0; i < col.getChildCount(); i++) {
            if (col.getChildAt(i) instanceof GridLayout) {
                GridLayout g = (GridLayout) col.getChildAt(i);
                grids.add(g);
                rows += g.getRowCount();
            }
        }
        if (rows == 0) return;
        int per = (overflow + rows - 1) / rows;
        for (GridLayout g : grids) {
            for (int i = 0; i < g.getChildCount(); i++) {
                View b = g.getChildAt(i);
                ViewGroup.LayoutParams lp = b.getLayoutParams();
                lp.height = Math.max(dp(MIN_BTN_DP), lp.height - per);
                b.setLayoutParams(lp);
            }
        }
    }

    private void renderTabs(List<Online> list, Online sel) {
        tabs.removeAllViews();
        tabBar.setVisibility(list.size() > 1 ? View.VISIBLE : View.GONE);
        if (list.size() < 2) return;
        for (Online o : list) {
            boolean active = o.pc.id.equals(sel.pc.id);
            TextView t = text((o.usb ? "⌁ " : "≋ ") + o.pc.name, 12, active ? Color.WHITE : MUTED, true);
            t.setPadding(dp(12), dp(6), dp(12), dp(6));
            GradientDrawable bg = new GradientDrawable();
            bg.setCornerRadius(dp(8));
            bg.setColor(active ? 0xFF1E293B : 0x00000000);
            bg.setStroke(dp(1), active ? (o.usb ? USB : WIFI) : 0xFF1E293B);
            t.setBackground(bg);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(-2, -2);
            lp.setMargins(0, 0, dp(8), 0);
            t.setOnClickListener(v -> select(o.pc.id));
            t.setOnLongClickListener(v -> { confirmForget(o.pc); return true; });
            tabs.addView(t, lp);
        }
    }

    private void select(String pcId) {
        selectedId = pcId;
        lastRender = "";
        io.execute(() -> store.touch(pcId));
        io.execute(this::refresh);
    }

    private void confirmForget(DeckStore.Pc pc) {
        new AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert)
                .setTitle("Quên máy " + pc.name + "?")
                .setMessage("Muốn dùng lại phải cắm cáp USB để ghép đôi lại.")
                .setNegativeButton("Hủy", null)
                .setPositiveButton("Quên máy này", (d, w) -> {
                    io.execute(() -> store.forget(pc.id));
                    if (pc.id.equals(selectedId)) selectedId = null;
                    lastRender = "";
                    io.execute(this::refresh);
                })
                .show();
    }

    private void showOffline(String title, String detail) {
        offTitle.setText(title);
        offDetail.setText(detail);
        setContentView(offline);
    }

    private View buildOffline() {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        box.setBackgroundColor(BG);
        box.addView(text("⚠", 40, ERR, false));
        offTitle = text("", 16, Color.WHITE, true);
        offTitle.setLetterSpacing(0.15f);
        offTitle.setPadding(0, dp(8), 0, dp(6));
        offDetail = text("", 12, MUTED, true);
        box.addView(offTitle);
        box.addView(offDetail);
        return box;
    }

    private LinearLayout newPage() {
        LinearLayout col = new LinearLayout(this);
        col.setOrientation(LinearLayout.VERTICAL);
        col.setPadding(dp(14), dp(2), dp(14), dp(22));
        return col;
    }

    private int pageWidth() {
        int w = pager == null ? 0 : pager.getWidth();
        return w > 0 ? w : getResources().getDisplayMetrics().widthPixels;
    }

    /** Left edge of the current page as laid out (robust if the width changed since it was built). */
    private int pageLeft() {
        View p = pages.getChildAt(page);
        return p == null ? 0 : p.getLeft();
    }

    private void renderPageDots() {
        screenPage.setShown(resumed && page == screenIdx);
        pageDots.removeAllViews();
        int n = pages.getChildCount();
        if (n < 2) return;
        for (int i = 0; i < n; i++) {
            View d = new View(this);
            boolean on = i == page;
            int accent = i < pageAccents.size() ? pageAccents.get(i) : USB;
            GradientDrawable core = new GradientDrawable();
            core.setCornerRadius(dp(4));
            core.setColor(on ? mixWhite(accent, 0.55f) : 0xFF475569);
            if (on) { // neon: bright core over a soft halo of the page colour
                GradientDrawable halo = new GradientDrawable();
                halo.setCornerRadius(dp(8));
                halo.setColor(withAlpha(accent, 0x55));
                android.graphics.drawable.LayerDrawable neon =
                        new android.graphics.drawable.LayerDrawable(new android.graphics.drawable.Drawable[] {halo, core});
                neon.setLayerInset(1, dp(4), dp(4), dp(4), dp(4));
                d.setBackground(neon);
            } else {
                d.setBackground(core);
            }
            LinearLayout.LayoutParams lp = on
                    ? new LinearLayout.LayoutParams(dp(28), dp(14))
                    : new LinearLayout.LayoutParams(dp(7), dp(7));
            lp.gravity = Gravity.CENTER_VERTICAL;
            lp.setMargins(on ? 0 : dp(4), 0, on ? 0 : dp(4), 0);
            pageDots.addView(d, lp);
        }
    }

    /** Go one page forward/back (dir 0 = settle back); wraps around past either end. */
    private void turn(int dir) {
        int n = pages.getChildCount();
        if (n == 0) return;
        int next = ((page + dir) % n + n) % n;
        boolean wrapped = dir != 0 && next != page + dir;
        page = next;
        if (wrapped) {
            slideWrap(dir);
        } else {
            pager.smoothScrollTo(pageLeft(), 0);
        }
        renderPageDots();
    }

    private static final long SLIDE_MS = 260, SLIDE_FRAME_MS = 16;

    /**
     * Past either end the target page is on the far side of the strip, so instead of scrolling
     * across every page the current one slides out and the target slides in from the other edge,
     * in the same direction as a normal swipe. Own timer: system animations are off on this phone.
     */
    private void slideWrap(int dir) {
        main.removeCallbacksAndMessages(pager);
        int w = pager.getWidth();
        long start = SystemClock.uptimeMillis();
        Runnable frame = new Runnable() {
            boolean swapped;

            @Override public void run() {
                float t = Math.min(1f, (SystemClock.uptimeMillis() - start) / (float) SLIDE_MS);
                if (t < 0.5f) {
                    float k = t * 2;                                  // old page leaves, speeding up
                    pager.setTranslationX(-dir * w * k * k);
                } else {
                    if (!swapped) { swapped = true; pager.scrollTo(pageLeft(), 0); }
                    float k = (1 - t) * 2;                            // new page arrives, slowing down
                    pager.setTranslationX(dir * w * k * k);
                }
                if (t < 1f) main.postAtTime(this, pager, SystemClock.uptimeMillis() + SLIDE_FRAME_MS);
                else pager.setTranslationX(0);
            }
        };
        main.postAtTime(frame, pager, start);
    }

    private View buildDeck() {
        pages = new LinearLayout(this);
        pager = new HorizontalScrollView(this) {
            private float downX;

            @Override public void fling(int velocityX) { } // turn() decides the page

            // Swipe direction comes from the finger itself, so swiping past the last page still works.
            @Override public boolean dispatchTouchEvent(MotionEvent ev) {
                int a = ev.getActionMasked();
                if (a == MotionEvent.ACTION_DOWN) downX = ev.getX();
                boolean r = super.dispatchTouchEvent(ev);
                if (a == MotionEvent.ACTION_UP || a == MotionEvent.ACTION_CANCEL) {
                    float dx = downX - ev.getX();
                    post(() -> turn(Math.abs(dx) < dp(12) ? 0 : (dx > 0 ? 1 : -1)));
                }
                return r;
            }
        };
        // real width is known only after layout (cutout / nav bar); rebuild pages when it changes
        pager.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> {
            if (r - l != or - ol) { lastRender = ""; io.execute(this::refresh); }
            else v.post(() -> { if (!v.isPressed()) pager.scrollTo(pageLeft(), 0); });
        });
        pager.setHorizontalScrollBarEnabled(false);
        pager.setOverScrollMode(View.OVER_SCROLL_NEVER);
        pager.addView(pages, new FrameLayout.LayoutParams(-2, -1));

        tabs = new LinearLayout(this);
        tabBar = new HorizontalScrollView(this);
        tabBar.setHorizontalScrollBarEnabled(false);
        tabBar.setPadding(dp(18), dp(8), dp(30), 0);
        tabBar.addView(tabs);
        LinearLayout column = new LinearLayout(this);
        column.setOrientation(LinearLayout.VERTICAL);
        column.setBackgroundColor(BG);
        column.addView(tabBar);
        column.addView(pager, new LinearLayout.LayoutParams(-1, 0, 1f));

        FrameLayout root = new FrameLayout(this);
        // MIUI "force dark" would dim every bright fill (the neon page dot); the deck is dark already
        if (Build.VERSION.SDK_INT >= 29) root.setForceDarkAllowed(false);
        root.addView(column);
        pageDots = new LinearLayout(this);
        FrameLayout.LayoutParams dl = new FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        dl.setMargins(0, 0, 0, dp(8));
        root.addView(pageDots, dl);
        View dot = new View(this);
        dotShape = new GradientDrawable();
        dotShape.setShape(GradientDrawable.OVAL);
        dotShape.setColor(USB);
        dot.setBackground(dotShape);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(dp(8), dp(8), Gravity.TOP | Gravity.END);
        lp.setMargins(0, dp(10), dp(12), 0);
        root.addView(dot, lp);
        return root;
    }

    private void addGroup(LinearLayout content, JSONObject g, Online sel) throws Exception {
        int accent = parseColor(g.optString("color"), USB);
        LinearLayout head = new LinearLayout(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.setPadding(dp(4), dp(2), dp(4), 0);
        // neon: near-white core in the group colour with a glow of the same colour around it
        TextView name = text("// " + g.optString("group").toUpperCase(), 12, mixWhite(accent, 0.45f), true);
        name.setLetterSpacing(0.15f);
        name.setTypeface(Typeface.create(Typeface.MONOSPACE, Typeface.BOLD));
        name.setShadowLayer(dp(6), 0, 0, accent);
        name.setPadding(dp(4), dp(1), dp(4), dp(1)); // room for the glow
        head.addView(name);
        View line = new View(this);
        line.setBackgroundColor(withAlpha(accent, 0x40));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, dp(1), 1f);
        lp.setMargins(dp(10), 0, 0, 0);
        head.addView(line, lp);
        content.addView(head);

        GridLayout grid = new GridLayout(this);
        grid.setColumnCount(COLUMNS);
        JSONArray buttons = g.getJSONArray("buttons");
        for (int i = 0; i < buttons.length(); i++) {
            JSONObject b = buttons.getJSONObject(i);
            grid.addView(makeButton(b, accent, sel, b.optBoolean("right") ? COLUMNS - 1 : i % COLUMNS));
        }
        content.addView(grid);
    }

    private View makeButton(JSONObject b, int groupAccent, Online sel, int column) {
        int accent = b.optBoolean("badge") ? groupAccent : parseColor(b.optString("color"), groupAccent);
        LinearLayout v = new LinearLayout(this);
        v.setOrientation(LinearLayout.VERTICAL);
        v.setGravity(Gravity.CENTER);
        v.setPadding(dp(4), dp(2), dp(4), dp(2));
        boolean hero = b.optBoolean("hero");
        GlowBorder bg = new GlowBorder(hero ? blend(CARD, accent, HERO_FILL) : CARD, accent, dp(12), dp(hero ? 2 : 1));
        v.setBackground(bg);
        Glow glow = new Glow(bg, column * WAVE_SPAN / COLUMNS); // phase by column: a left-to-right wave
        glows.add(glow);

        android.graphics.Bitmap avatar = decodeImg(b.optString("img"));
        if (avatar != null) {
            android.widget.ImageView img = new android.widget.ImageView(this);
            img.setImageBitmap(avatar);
            img.setScaleType(android.widget.ImageView.ScaleType.CENTER_CROP);
            GradientDrawable circle = new GradientDrawable();
            circle.setShape(GradientDrawable.OVAL);
            circle.setColor(CARD);
            img.setBackground(circle);
            img.setClipToOutline(true);
            v.addView(img, new LinearLayout.LayoutParams(dp(30), dp(30)));
        } else if (b.optBoolean("badge")) {
            TextView badge = text(b.optString("icon"), 15, Color.WHITE, false);
            badge.setTypeface(Typeface.DEFAULT_BOLD);
            GradientDrawable circle = new GradientDrawable();
            circle.setShape(GradientDrawable.OVAL);
            circle.setColor(parseColor(b.optString("color"), CARD));
            circle.setStroke(dp(1), accent);
            badge.setBackground(circle);
            v.addView(badge, new LinearLayout.LayoutParams(dp(30), dp(30)));
        } else {
            v.addView(text(b.optString("icon"), 20, Color.WHITE, false));
        }
        TextView label = text(b.optString("label"), 13, Color.WHITE, false);
        label.setTypeface(Typeface.DEFAULT_BOLD);
        label.setMaxLines(1);
        label.setPadding(dp(2), dp(2), dp(2), 0);
        label.setAutoSizeTextTypeUniformWithConfiguration(9, 13, 1, android.util.TypedValue.COMPLEX_UNIT_SP);
        v.addView(label, new LinearLayout.LayoutParams(-1, dp(20)));


        int m = dp(3);
        GridLayout.LayoutParams lp = new GridLayout.LayoutParams();
        lp.width = (pageWidth() - dp(28)) / COLUMNS - 2 * m;
        lp.height = dp(70);
        lp.setMargins(m, m, m, m);
        v.setLayoutParams(lp);

        v.setOnTouchListener((view, ev) -> {
            int a = ev.getAction();
            if (a == MotionEvent.ACTION_DOWN) { glow.held = true; bg.setPressed(true); }
            if (a == MotionEvent.ACTION_UP) buzz();
            if (a == MotionEvent.ACTION_UP || a == MotionEvent.ACTION_CANCEL) {
                glow.held = false; bg.setPressed(false);
            }
            return false;
        });
        if (b.optBoolean("right")) lp.columnSpec = GridLayout.spec(COLUMNS - 1);
        String path = "/run/" + b.optString("id");
        Runnable run = () -> press.execute(() -> {
            boolean ok = DeckNet.call(sel.base, "POST", path, null, store.phoneId(), sel.pc.key, sel.clockOffset) != null;
            if (ok) store.touch(sel.pc.id);
            else main.post(() -> flashError(sel.usb));
        });
        String confirm = b.optString("confirm");
        v.setOnClickListener(view -> {
            if (confirm.isEmpty()) { run.run(); return; }
            new AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert).setTitle(confirm)
                    .setNegativeButton("Hủy", null)
                    .setPositiveButton(b.optString("label"), (d, w) -> run.run())
                    .show();
        });
        return v;
    }

    private void addStatsPage(LinearLayout col) throws Exception {
        col.setPadding(col.getPaddingLeft(), dp(14), col.getPaddingRight(), col.getPaddingBottom()); // no title
        LinearLayout top = new LinearLayout(this), bottom = new LinearLayout(this);
        cpuVal = new TextView(this); cpuSub = new TextView(this); cpuBar = new LinearLayout(this);
        ramVal = new TextView(this); ramSub = new TextView(this); ramBar = new LinearLayout(this);
        batVal = new TextView(this); batSub = new TextView(this); batBar = new LinearLayout(this);
        netVal = new TextView(this); netSub = new TextView(this);
        gpuVal = new TextView(this); gpuSub = new TextView(this); gpuBar = new LinearLayout(this);
        top.addView(statTile("CPU", cpuVal, cpuSub, cpuBar, 0xFF22D3EE, 0));   // hardware: 3 equal columns
        top.addView(statTile("GPU", gpuVal, gpuSub, gpuBar, 0xFFF472B6, 1));
        top.addView(statTile("RAM", ramVal, ramSub, ramBar, 0xFFA78BFA, 2));
        bottom.addView(statTile("MẠNG", netVal, netSub, null, 0xFFFBBF24, 0)); // network + battery: 2 halves
        PanicButton panic = new PanicButton(this);
        panic.setOnClickListener(v -> { buzz(); previewClean(); });
        bottom.addView(panic, new LinearLayout.LayoutParams(0, -1, 0.6f));
        bottom.addView(statTile("PIN", batVal, batSub, batBar, 0xFF34D399, 2));
        col.addView(top, new LinearLayout.LayoutParams(-1, 0, 1f)); // the two rows share the page height
        col.addView(bottom, new LinearLayout.LayoutParams(-1, 0, 1f));
    }

    private View statTile(String name, TextView val, TextView sub, LinearLayout bar, int accent, int i) {
        LinearLayout v = new LinearLayout(this);
        v.setOrientation(LinearLayout.VERTICAL);
        v.setGravity(Gravity.CENTER);
        v.setPadding(dp(10), dp(10), dp(10), dp(10));
        GlowBorder bg = new GlowBorder(CARD, accent, dp(12), dp(1));
        v.setBackground(bg);
        glows.add(new Glow(bg, i * WAVE_SPAN / 3));
        TextView title = text(name, 11, mixWhite(accent, 0.45f), true);
        title.setLetterSpacing(0.2f);
        title.setShadowLayer(dp(5), 0, 0, accent);
        v.addView(title);
        val.setText("…");
        val.setTextSize(30);
        val.setTextColor(Color.WHITE);
        val.setTypeface(Typeface.create(Typeface.MONOSPACE, Typeface.BOLD));
        val.setGravity(Gravity.CENTER);
        val.setMaxLines(1);
        val.setAutoSizeTextTypeUniformWithConfiguration(14, 30, 1, android.util.TypedValue.COMPLEX_UNIT_SP);
        v.addView(val, new LinearLayout.LayoutParams(-1, dp(44)));
        sub.setTextSize(11);
        sub.setTextColor(MUTED);
        sub.setTypeface(Typeface.MONOSPACE);
        sub.setGravity(Gravity.CENTER);
        sub.setMaxLines(1);
        v.addView(sub);
        if (bar != null) {
            GradientDrawable track = new GradientDrawable();
            track.setCornerRadius(dp(3));
            track.setColor(0xFF1E293B);
            bar.setBackground(track);
            View fill = new View(this);
            GradientDrawable f = new GradientDrawable();
            f.setCornerRadius(dp(3));
            f.setColor(accent);
            fill.setBackground(f);
            bar.addView(fill, new LinearLayout.LayoutParams(0, -1, 0));
            bar.addView(new View(this), new LinearLayout.LayoutParams(0, -1, 100));
            LinearLayout.LayoutParams bl = new LinearLayout.LayoutParams(-1, dp(6));
            bl.setMargins(dp(4), dp(10), dp(4), 0);
            v.addView(bar, bl);
        }
        int m = dp(5);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, -1, 1f);
        lp.setMargins(m, m, m, m);
        v.setLayoutParams(lp);
        return v;
    }

    private static void setBar(LinearLayout bar, int pct) {
        if (bar == null || bar.getChildCount() < 2) return;
        pct = Math.max(0, Math.min(100, pct));
        ((LinearLayout.LayoutParams) bar.getChildAt(0).getLayoutParams()).weight = pct;
        ((LinearLayout.LayoutParams) bar.getChildAt(1).getLayoutParams()).weight = 100 - pct;
        bar.requestLayout();
    }

    /** Phone-side weather every 30 min (1 min retry when offline); the PC is never involved. */
    private void pollWeather() {
        press.execute(() -> {
            Weather.Data data = Weather.fetch();
            main.post(() -> {
                info.tick();
                if (data != null) info.setWeather(data);
                main.postDelayed(this::pollWeather, data != null ? WEATHER_MS : WEATHER_RETRY_MS);
            });
        });
    }

    /** Every 2 s, but only while the "Máy tính" page is on screen: elsewhere the PC is never asked. */
    private void pollStats() {
        main.postDelayed(this::pollStats, STATS_MS);
        Online sel = current;
        if (!resumed || sel == null || page != statsPage || deck.getParent() == null) return;
        if (!statsBusy.compareAndSet(false, true)) return; // the previous read is still out
        press.execute(() -> {
            String body = DeckNet.call(sel.base, "GET", "/stats", null, store.phoneId(), sel.pc.key, sel.clockOffset);
            statsBusy.set(false);
            main.post(() -> showStats(body));
        });
    }

    private void showStats(String body) {
        if (cpuVal == null) return;
        if (body == null) { // old deck-server without /stats, or a dropped request
            cpuSub.setText("không đọc được");
            return;
        }
        try {
            JSONObject s = new JSONObject(body);
            int cpu = s.getInt("cpu");
            cpuVal.setText(cpu < 0 ? "…" : cpu + "%");
            cpuSub.setText("đang dùng");
            setBar(cpuBar, cpu);
            double used = s.getDouble("ramUsed"), total = s.getDouble("ramTotal");
            int ramPct = total > 0 ? (int) Math.round(100 * used / total) : 0;
            ramVal.setText(ramPct + "%");
            ramSub.setText(String.format(java.util.Locale.US, "%.1f / %.0f GB", used, total));
            setBar(ramBar, ramPct);
            int bat = s.getInt("battery");
            batVal.setText(bat < 0 ? "—" : bat + "%");
            batSub.setText(bat < 0 ? "không có pin" : s.getBoolean("charging") ? "⚡ đang sạc" : "dùng pin");
            setBar(batBar, Math.max(bat, 0));
            showGpu(s.optJSONArray("gpus"));
            double down = s.getDouble("down"), up = s.getDouble("up");
            netVal.setText(down < 0 ? "…" : "↓" + rate(down));
            netSub.setText(up < 0 ? "" : "↑ " + rate(up));
        } catch (Exception ignored) {
            // malformed reply: keep the last numbers
        }
    }

    /** Main number = discrete card (listed first); the line below = the other GPUs, short names. */
    private void showGpu(JSONArray gpus) throws Exception {
        if (gpus == null || gpus.length() == 0) { gpuVal.setText("…"); gpuSub.setText(""); return; }
        int main = gpus.getJSONObject(0).getInt("pct");
        gpuVal.setText(main < 0 ? "nghỉ" : main + "%");
        setBar(gpuBar, Math.max(main, 0));
        StringBuilder rest = new StringBuilder();
        for (int i = 1; i < gpus.length(); i++) {
            JSONObject g = gpus.getJSONObject(i);
            int pct = g.getInt("pct");
            if (rest.length() > 0) rest.append(" · ");
            rest.append(g.getString("name").split(" ")[0]).append(' ').append(pct < 0 ? "nghỉ" : pct + "%");
        }
        gpuSub.setText(rest.length() > 0 ? rest : gpus.getJSONObject(0).getString("name").split(" ")[0]);
    }

    /** Step 1: ask the PC what a clean would do, and show it before anything is touched. */
    private void previewClean() {
        Online sel = current;
        if (sel == null) return;
        press.execute(() -> {
            String body = DeckNet.call(sel.base, "GET", "/clean", null, store.phoneId(), sel.pc.key, sel.clockOffset);
            main.post(() -> confirmClean(sel, body));
        });
    }

    private void confirmClean(Online sel, String body) {
        if (body == null) { flashError(sel.usb); return; }
        try {
            JSONObject r = new JSONObject(body);
            JSONArray hung = r.optJSONArray("hung");
            StringBuilder msg = new StringBuilder();
            msg.append("• Xoá ").append(r.getInt("tempFiles")).append(" file tạm cũ hơn 1 ngày (")
                    .append(size(r.getLong("tempBytes"))).append(")\n");
            if (hung != null && hung.length() > 0) {
                msg.append("• Đóng ứng dụng đang treo:");
                for (int i = 0; i < hung.length(); i++) msg.append(" ").append(hung.getJSONObject(i).getString("name"));
                msg.append("\n");
            } else {
                msg.append("• Không có ứng dụng nào bị treo\n");
            }
            msg.append("• Làm mới bộ nhớ đệm DNS\n\nỨng dụng đang chạy bình thường không bị đóng.");
            new AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert)
                    .setTitle("Dọn nhanh máy tính?")
                    .setMessage(msg)
                    .setNegativeButton("Hủy", null)
                    .setPositiveButton("Dọn ngay", (d, w) -> runClean(sel))
                    .show();
        } catch (Exception e) {
            flashError(sel.usb);
        }
    }

    /** Step 2: do it; the PC re-checks which apps are still frozen at this moment. */
    private void runClean(Online sel) {
        press.execute(() -> {
            String body = DeckNet.call(sel.base, "POST", "/clean", null, store.phoneId(), sel.pc.key, sel.clockOffset);
            main.post(() -> {
                if (body == null) { flashError(sel.usb); return; }
                try {
                    JSONObject r = new JSONObject(body);
                    JSONArray hung = r.optJSONArray("hung");
                    String text = "Đã dọn " + size(r.getLong("tempBytes")) + " file tạm"
                            + (hung != null && hung.length() > 0 ? ", đóng " + hung.length() + " ứng dụng treo" : "");
                    android.widget.Toast.makeText(this, text, android.widget.Toast.LENGTH_LONG).show();
                } catch (Exception e) {
                    flashError(sel.usb);
                }
            });
        });
    }

    private static String size(long b) {
        if (b >= 1L << 30) return String.format(java.util.Locale.US, "%.1f GB", b / (double) (1L << 30));
        if (b >= 1L << 20) return String.format(java.util.Locale.US, "%.0f MB", b / (double) (1L << 20));
        return String.format(java.util.Locale.US, "%.0f KB", b / 1024.0);
    }

    private static String rate(double bps) {
        if (bps >= 1 << 20) return String.format(java.util.Locale.US, "%.1f MB/s", bps / (1 << 20));
        if (bps >= 1 << 10) return String.format(java.util.Locale.US, "%.0f KB/s", bps / (1 << 10));
        return String.format(java.util.Locale.US, "%.0f B/s", bps);
    }

    /** Dot blinks red briefly when the PC could not run a command. */
    private void flashError(boolean usb) {
        dotShape.setColor(ERR);
        main.removeCallbacksAndMessages(dotShape);
        main.postAtTime(() -> dotShape.setColor(usb ? USB : WIFI), dotShape, SystemClock.uptimeMillis() + FLASH_MS);
    }

    private static final long GLOW_FRAME_MS = 33; // 30 fps: the travelling streak needs it to look smooth

    /**
     * Own timer rather than ValueAnimator: the phone runs with animator_duration_scale = 0
     * (set while slimming it down), which would freeze every system animation.
     */
    private void startGlow() {
        int stroke = dp(1);
        long start = SystemClock.uptimeMillis();
        Runnable frame = new Runnable() {
            @Override public void run() {
                long now = SystemClock.uptimeMillis() - start;
                float t = (now % GLOW_PERIOD_MS) / (float) GLOW_PERIOD_MS;
                float angle = 360f * (now % SPIN_PERIOD_MS) / SPIN_PERIOD_MS;
                main.postDelayed(this, GLOW_FRAME_MS);
                if (!resumed || page == screenIdx || deck.getParent() == null) return; // nothing to see
                for (Glow g : glows) {
                    if (g.held) continue;
                    double k = 0.5 + 0.5 * Math.sin(2 * Math.PI * (t - g.phase));
                    g.bg.frame(angle, (float) k);
                }
            }
        };
        main.post(frame);
    }
    // ---------- helpers ----------

    private static final long TAP_MS = 70; // a firm "thunk" on the Redmi 9 motor (40 ms felt too light)

    /** Short haptic tick on every press (its own vibrator, so MIUI's touch-feedback setting does not mute it). */
    private void buzz() {
        android.os.Vibrator vib = (android.os.Vibrator) getSystemService(VIBRATOR_SERVICE);
        if (vib == null || !vib.hasVibrator()) return;
        vib.vibrate(android.os.VibrationEffect.createOneShot(TAP_MS, 255));
    }

    private TextView text(String s, int sp, int color, boolean mono) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(sp);
        t.setTextColor(color);
        t.setGravity(Gravity.CENTER);
        if (mono) t.setTypeface(Typeface.MONOSPACE);
        return t;
    }

    private static final int AVATAR_PX = 96; // 30dp on this phone is ~83px
    private static final java.util.regex.Pattern IMG_FIELD = java.util.regex.Pattern.compile("\"img\"\\s*:\\s*\"([^\"]+)\"");
    /** Decoded button images, keyed by their base64; rebuilt off the UI thread on each /buttons read. */
    private static volatile java.util.Map<String, android.graphics.Bitmap> images = new java.util.HashMap<>();

    /** Background thread: decode (downscaled) every image in the button list before render needs it. */
    private static void prepareImages(String json) {
        if (json == null) return;
        java.util.Map<String, android.graphics.Bitmap> old = images, next = new java.util.HashMap<>();
        java.util.regex.Matcher m = IMG_FIELD.matcher(json);
        while (m.find()) {
            String b64 = m.group(1).replace("\\/", "/");
            android.graphics.Bitmap bmp = old.get(b64);
            if (bmp == null) bmp = decodeSmall(b64);
            if (bmp != null) next.put(b64, bmp);
        }
        images = next;
    }

    private static android.graphics.Bitmap decodeSmall(String b64) {
        try {
            byte[] raw = android.util.Base64.decode(b64, android.util.Base64.DEFAULT);
            android.graphics.BitmapFactory.Options o = new android.graphics.BitmapFactory.Options();
            o.inJustDecodeBounds = true;
            android.graphics.BitmapFactory.decodeByteArray(raw, 0, raw.length, o);
            int sample = 1;
            while (Math.min(o.outWidth, o.outHeight) / (sample * 2) >= AVATAR_PX) sample *= 2;
            o = new android.graphics.BitmapFactory.Options();
            o.inSampleSize = sample;
            return android.graphics.BitmapFactory.decodeByteArray(raw, 0, raw.length, o);
        } catch (Exception e) {
            return null;
        }
    }

    private static android.graphics.Bitmap decodeImg(String b64) {
        if (b64 == null || b64.isEmpty()) return null;
        android.graphics.Bitmap bmp = images.get(b64);
        return bmp != null ? bmp : decodeSmall(b64); // not prepared yet: decode now (rare)
    }

    private static final float HERO_FILL = 0.28f; // how much of the accent tints a hero button

    private static int blend(int base, int over, float k) {
        return Color.rgb((int) (Color.red(base) + (Color.red(over) - Color.red(base)) * k),
                (int) (Color.green(base) + (Color.green(over) - Color.green(base)) * k),
                (int) (Color.blue(base) + (Color.blue(over) - Color.blue(base)) * k));
    }

    private static int mixWhite(int c, float k) {
        int r = Color.red(c), g = Color.green(c), b = Color.blue(c);
        return Color.rgb(r + (int) ((255 - r) * k), g + (int) ((255 - g) * k), b + (int) ((255 - b) * k));
    }

    private static int withAlpha(int color, int alpha) {
        return (color & 0x00FFFFFF) | (alpha << 24);
    }

    private static int parseColor(String s, int fallback) {
        try { return Color.parseColor(s); } catch (Exception e) { return fallback; }
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    @Override
    protected void onResume() {
        super.onResume();
        resumed = true;
        TailscaleKick.connect(this);
        hideSystemBars();
        if (screenPage != null && deck.getParent() != null) screenPage.setShown(page == screenIdx);
    }

    /** A dialog (confirm, clean) brings the bars back when it closes; hide them again on refocus. */
    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) hideSystemBars();
    }

    private void hideSystemBars() {
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN
                | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                | View.SYSTEM_UI_FLAG_LAYOUT_STABLE);
    }

    @Override
    protected void onPause() {
        super.onPause();
        resumed = false;
        screenPage.setShown(false);
    }

    @Override
    protected void onDestroy() {
        main.removeCallbacksAndMessages(null);
        screenPage.setShown(false);
        io.shutdownNow();
        super.onDestroy();
    }

    @Override
    public void onBackPressed() {
        // launcher: Back never leaves the deck
    }
}
