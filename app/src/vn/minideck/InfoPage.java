package vn.minideck;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.RectF;
import android.graphics.Shader;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.Calendar;
import java.util.HashMap;
import java.util.Map;

/**
 * Phone-only page: month calendar (solar + lunar, weekends tinted, holidays with an icon) on the
 * left, 10-day weather in the iPhone style on the right. Nothing here asks the PC for anything.
 */
final class InfoPage {
    private static final int CARD = 0xFF111723, MUTED = 0xFF6B7A90, LINE = 0xFF1E293B;
    private static final int CAL_ACCENT = 0xFF22D3EE, SAT = 0xFF93C5FD, SUN = 0xFFFCA5A5, LUNAR_NEW = 0xFFFBBF24;
    private static final String[] WEEKDAYS = {"T2", "T3", "T4", "T5", "T6", "T7", "CN"};
    private static final String[] DAY_NAMES = {"Chủ nhật", "Thứ hai", "Thứ ba", "Thứ tư", "Thứ năm", "Thứ sáu", "Thứ bảy"};
    private static final Map<String, String[]> SOLAR = new HashMap<>(), LUNAR = new HashMap<>();

    static {
        SOLAR.put("1/1", new String[] {"🎉", "Tết Dương lịch"});
        SOLAR.put("14/2", new String[] {"💝", "Valentine"});
        SOLAR.put("8/3", new String[] {"🌷", "Quốc tế Phụ nữ"});
        SOLAR.put("30/4", new String[] {"🇻🇳", "Giải phóng miền Nam"});
        SOLAR.put("1/5", new String[] {"🛠️", "Quốc tế Lao động"});
        SOLAR.put("1/6", new String[] {"🧸", "Quốc tế Thiếu nhi"});
        SOLAR.put("2/9", new String[] {"🇻🇳", "Quốc khánh"});
        SOLAR.put("20/10", new String[] {"🌸", "Phụ nữ Việt Nam"});
        SOLAR.put("20/11", new String[] {"📚", "Nhà giáo Việt Nam"});
        SOLAR.put("24/12", new String[] {"🎄", "Đêm Giáng sinh"});
        SOLAR.put("25/12", new String[] {"🎄", "Giáng sinh"});
        LUNAR.put("1/1", new String[] {"🧧", "Tết Nguyên đán"});
        LUNAR.put("2/1", new String[] {"🧧", "Mùng 2 Tết"});
        LUNAR.put("3/1", new String[] {"🧧", "Mùng 3 Tết"});
        LUNAR.put("15/1", new String[] {"🏮", "Rằm tháng Giêng"});
        LUNAR.put("10/3", new String[] {"🏯", "Giỗ Tổ Hùng Vương"});
        LUNAR.put("15/4", new String[] {"🪷", "Lễ Phật đản"});
        LUNAR.put("5/5", new String[] {"🍑", "Tết Đoan ngọ"});
        LUNAR.put("15/7", new String[] {"🪷", "Lễ Vu Lan"});
        LUNAR.put("15/8", new String[] {"🥮", "Tết Trung thu"});
        LUNAR.put("23/12", new String[] {"🐟", "Ông Công ông Táo"});
    }

    private final Context ctx;
    private final float density;
    final LinearLayout view;
    private final LinearLayout grid, weatherBox, nowBox;
    private final TextView clock, clockDate;
    private final TextView monthTitle, monthLunar, dayInfo;
    private int year, month; // month 0-11, as Calendar
    private String today = "";
    private Weather.Data weather;

    InfoPage(Context ctx) {
        this.ctx = ctx;
        density = ctx.getResources().getDisplayMetrics().density;
        view = new LinearLayout(ctx);

        LinearLayout cal = card();
        LinearLayout head = new LinearLayout(ctx);
        head.setGravity(Gravity.CENTER_VERTICAL);
        TextView prev = text("‹", 22, Color.WHITE, false), next = text("›", 22, Color.WHITE, false);
        prev.setPadding(dp(12), 0, dp(12), 0);
        next.setPadding(dp(12), 0, dp(12), 0);
        LinearLayout titles = new LinearLayout(ctx);
        titles.setOrientation(LinearLayout.VERTICAL);
        titles.setGravity(Gravity.CENTER);
        monthTitle = text("", 14, mix(CAL_ACCENT, 0.45f), true);
        monthTitle.setTypeface(Typeface.create(Typeface.MONOSPACE, Typeface.BOLD));
        monthTitle.setLetterSpacing(0.12f);
        monthTitle.setShadowLayer(dp(6), 0, 0, CAL_ACCENT);
        monthLunar = text("", 10, MUTED, true);
        titles.addView(monthTitle);
        titles.addView(monthLunar);
        head.addView(prev);
        head.addView(titles, new LinearLayout.LayoutParams(0, -2, 1f));
        head.addView(next);
        cal.addView(head);
        LinearLayout week = new LinearLayout(ctx);
        week.setPadding(0, dp(4), 0, dp(2));
        for (int i = 0; i < 7; i++) {
            week.addView(text(WEEKDAYS[i], 10, i == 5 ? SAT : i == 6 ? SUN : MUTED, true),
                    new LinearLayout.LayoutParams(0, -2, 1f));
        }
        cal.addView(week);
        grid = new LinearLayout(ctx);
        grid.setOrientation(LinearLayout.VERTICAL);
        cal.addView(grid, new LinearLayout.LayoutParams(-1, 0, 1f));
        dayInfo = text("", 10, 0xFFCBD5E1, false);
        dayInfo.setMaxLines(1);
        dayInfo.setPadding(0, dp(4), 0, 0);
        cal.addView(dayInfo);
        prev.setOnClickListener(v -> shift(-1));
        next.setOnClickListener(v -> shift(1));
        titles.setOnClickListener(v -> { goToday(); render(); });

        LinearLayout right = card();
        LinearLayout top = new LinearLayout(ctx);
        top.setGravity(Gravity.CENTER_VERTICAL);
        LinearLayout clockCol = new LinearLayout(ctx);
        clockCol.setOrientation(LinearLayout.VERTICAL);
        clock = text("", 44, mix(CAL_ACCENT, 0.7f), false);
        clock.setTypeface(Typeface.create("sans-serif-thin", Typeface.NORMAL));
        clock.setShadowLayer(dp(10), 0, 0, CAL_ACCENT);
        clock.setIncludeFontPadding(false);
        clock.setGravity(Gravity.START);
        clockDate = text("", 11, MUTED, true);
        clockDate.setGravity(Gravity.START);
        clockDate.setLetterSpacing(0.08f);
        clockCol.addView(clock);
        clockCol.addView(clockDate);
        top.addView(clockCol, new LinearLayout.LayoutParams(0, -2, 1f));
        nowBox = new LinearLayout(ctx);
        nowBox.setGravity(Gravity.CENTER_VERTICAL | Gravity.END);
        top.addView(nowBox);
        right.addView(top);
        View rule = new View(ctx);
        rule.setBackgroundColor(LINE);
        LinearLayout.LayoutParams rl = new LinearLayout.LayoutParams(-1, dp(1));
        rl.setMargins(0, dp(6), 0, dp(2));
        right.addView(rule, rl);
        weatherBox = new LinearLayout(ctx);
        weatherBox.setOrientation(LinearLayout.VERTICAL);
        right.addView(weatherBox, new LinearLayout.LayoutParams(-1, 0, 1f));
        LinearLayout.LayoutParams cl = new LinearLayout.LayoutParams(0, -1, 1.15f);
        cl.setMargins(dp(5), dp(5), dp(5), dp(5));
        view.addView(cal, cl);
        LinearLayout.LayoutParams wl = new LinearLayout.LayoutParams(0, -1, 1f);
        wl.setMargins(dp(5), dp(5), dp(5), dp(5));
        view.addView(right, wl);

        goToday();
        render();
        renderWeather();
        tickClock();
    }

    private static final String[] MONTHS_SHORT = {"", "Th1", "Th2", "Th3", "Th4", "Th5", "Th6", "Th7", "Th8", "Th9",
            "Th10", "Th11", "Th12"};

    /** HH:mm with smaller seconds; re-posts itself on the next whole second (cheap: one setText). */
    private void tickClock() {
        Calendar c = Calendar.getInstance();
        String hm = two(c.get(Calendar.HOUR_OF_DAY)) + ":" + two(c.get(Calendar.MINUTE));
        android.text.SpannableString t = new android.text.SpannableString(hm + " " + two(c.get(Calendar.SECOND)));
        t.setSpan(new android.text.style.RelativeSizeSpan(0.4f), hm.length(), t.length(), 0);
        t.setSpan(new android.text.style.ForegroundColorSpan(MUTED), hm.length(), t.length(), 0);
        clock.setText(t);
        clockDate.setText(DAY_NAMES[c.get(Calendar.DAY_OF_WEEK) - 1].toUpperCase() + " · "
                + c.get(Calendar.DAY_OF_MONTH) + " " + MONTHS_SHORT[c.get(Calendar.MONTH) + 1].toUpperCase());
        view.postDelayed(this::tickClock, 1000 - c.get(Calendar.MILLISECOND));
    }

    /** Detach from the previous page column so a rebuilt deck can host the same view. */
    View detached() {
        if (view.getParent() instanceof ViewGroup) ((ViewGroup) view.getParent()).removeView(view);
        return view;
    }

    /** Called periodically: after midnight the "today" mark moves. */
    void tick() {
        if (!todayKey().equals(today)) { goToday(); render(); }
    }

    void setWeather(Weather.Data d) {
        weather = d;
        renderWeather();
    }

    // ---------- calendar ----------

    private void goToday() {
        Calendar c = Calendar.getInstance();
        year = c.get(Calendar.YEAR);
        month = c.get(Calendar.MONTH);
        today = todayKey();
        dayInfo.setText(describe(c));
    }

    private static String todayKey() {
        Calendar c = Calendar.getInstance();
        return c.get(Calendar.YEAR) + "-" + c.get(Calendar.DAY_OF_YEAR);
    }

    private void shift(int by) {
        month += by;
        if (month < 0) { month = 11; year--; }
        if (month > 11) { month = 0; year++; }
        render();
    }

    private void render() {
        monthTitle.setText("THÁNG " + (month + 1) + " · " + year);
        Calendar mid = Calendar.getInstance();
        mid.set(year, month, 15);
        int[] l = Lunar.convert(15, month + 1, year);
        monthLunar.setText("Âm lịch tháng " + l[1] + " năm " + Lunar.yearName(l[2]));

        grid.removeAllViews();
        Calendar c = Calendar.getInstance();
        c.set(year, month, 1, 12, 0, 0);
        int lead = (c.get(Calendar.DAY_OF_WEEK) + 5) % 7; // Monday first
        c.add(Calendar.DAY_OF_MONTH, -lead);
        Calendar now = Calendar.getInstance();
        for (int r = 0; r < 6; r++) {
            LinearLayout row = new LinearLayout(ctx);
            for (int i = 0; i < 7; i++) {
                LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, -1, 1f);
                lp.setMargins(dp(2), dp(2), dp(2), dp(2));
                row.addView(cell((Calendar) c.clone(), i, now), lp);
                c.add(Calendar.DAY_OF_MONTH, 1);
            }
            grid.addView(row, new LinearLayout.LayoutParams(-1, 0, 1f));
        }
    }

    private View cell(Calendar c, int col, Calendar now) {
        int d = c.get(Calendar.DAY_OF_MONTH), m = c.get(Calendar.MONTH) + 1, y = c.get(Calendar.YEAR);
        int[] l = Lunar.convert(d, m, y);
        boolean isToday = y == now.get(Calendar.YEAR) && c.get(Calendar.DAY_OF_YEAR) == now.get(Calendar.DAY_OF_YEAR);
        boolean inMonth = m - 1 == month;
        String[] holiday = holiday(d, m, l);

        LinearLayout v = new LinearLayout(ctx);
        v.setOrientation(LinearLayout.VERTICAL);
        v.setGravity(Gravity.CENTER);
        GradientDrawable bg = new GradientDrawable();
        bg.setCornerRadius(dp(7));
        bg.setColor(col == 5 ? 0x2460A5FA : col == 6 ? 0x24F87171 : 0x00000000); // weekend tint
        if (isToday) {
            bg.setColor(0x4022D3EE);
            bg.setStroke(dp(2), CAL_ACCENT);
        }
        v.setBackground(bg);
        TextView solar = text(String.valueOf(d), 14, col == 5 ? SAT : col == 6 ? SUN : Color.WHITE, false);
        solar.setTypeface(Typeface.DEFAULT_BOLD);
        solar.setIncludeFontPadding(false);
        String lunarText = l[0] == 1 ? l[0] + "/" + l[1] + (l[3] == 1 ? "N" : "") : String.valueOf(l[0]);
        if (holiday != null) lunarText = holiday[0] + " " + lunarText;
        TextView lunar = text(lunarText, 9, l[0] == 1 ? LUNAR_NEW : MUTED, false);
        lunar.setIncludeFontPadding(false);
        v.addView(solar);
        v.addView(lunar);
        if (!inMonth) v.setAlpha(0.3f);
        v.setOnClickListener(x -> dayInfo.setText(describe(c)));
        return v;
    }

    private static String[] holiday(int d, int m, int[] l) {
        if (l[3] == 0) {
            String[] h = LUNAR.get(l[0] + "/" + l[1]);
            if (h != null) return h;
        }
        return SOLAR.get(d + "/" + m);
    }

    private static String describe(Calendar c) {
        int d = c.get(Calendar.DAY_OF_MONTH), m = c.get(Calendar.MONTH) + 1, y = c.get(Calendar.YEAR);
        int[] l = Lunar.convert(d, m, y);
        String[] h = holiday(d, m, l);
        return DAY_NAMES[c.get(Calendar.DAY_OF_WEEK) - 1] + ", " + two(d) + "/" + two(m) + "/" + y
                + "  ·  Âm lịch " + l[0] + "/" + l[1] + (l[3] == 1 ? " (nhuận)" : "") + " " + Lunar.yearName(l[2])
                + (h != null ? "  ·  " + h[0] + " " + h[1] : "");
    }

    private static String two(int v) { return v < 10 ? "0" + v : String.valueOf(v); }

    // ---------- weather ----------

    private void renderWeather() {
        weatherBox.removeAllViews();
        nowBox.removeAllViews();
        if (weather == null) {
            weatherBox.setGravity(Gravity.CENTER);
            weatherBox.addView(text("đang tải thời tiết…", 12, MUTED, true));
            return;
        }
        weatherBox.setGravity(Gravity.NO_GRAVITY);
        nowBox.addView(text(Weather.icon(weather.code, weather.day), 28, Color.WHITE, false));
        LinearLayout desc = new LinearLayout(ctx);
        desc.setOrientation(LinearLayout.VERTICAL);
        desc.setPadding(dp(8), 0, 0, 0);
        TextView temp = text(weather.now + "°", 28, Color.WHITE, false);
        temp.setTypeface(Typeface.create("sans-serif-light", Typeface.NORMAL));
        temp.setGravity(Gravity.END);
        temp.setIncludeFontPadding(false);
        TextView what = text(Weather.describe(weather.code) + " · " + Weather.CITY, 11, Color.WHITE, false);
        what.setGravity(Gravity.END);
        TextView more = text("Cảm giác " + weather.feels + "° · Ẩm " + weather.humidity + "%", 9, MUTED, false);
        more.setGravity(Gravity.END);
        desc.addView(temp);
        desc.addView(what);
        desc.addView(more);
        nowBox.addView(desc);

        int lo = Integer.MAX_VALUE, hi = Integer.MIN_VALUE;
        for (Weather.Day d : weather.days) { lo = Math.min(lo, d.min); hi = Math.max(hi, d.max); }
        for (int i = 0; i < weather.days.length; i++) {
            weatherBox.addView(dayRow(weather.days[i], i, lo, hi), new LinearLayout.LayoutParams(-1, 0, 1f));
        }
    }

    private View dayRow(Weather.Day d, int i, int lo, int hi) {
        LinearLayout r = new LinearLayout(ctx);
        r.setGravity(Gravity.CENTER_VERTICAL);
        String name = i == 0 ? "Nay" : weekdayOf(d.date);
        TextView n = text(name, 12, i == 0 ? Color.WHITE : 0xFFCBD5E1, false);
        n.setGravity(Gravity.START | Gravity.CENTER_VERTICAL);
        n.setTypeface(Typeface.DEFAULT_BOLD);
        r.addView(n, new LinearLayout.LayoutParams(dp(38), -2));
        r.addView(text(Weather.icon(d.code, true), 14, Color.WHITE, false), new LinearLayout.LayoutParams(dp(26), -2));
        TextView rain = text(d.rain >= 20 ? d.rain + "%" : "", 10, 0xFF7DD3FC, false);
        r.addView(rain, new LinearLayout.LayoutParams(dp(34), -2));
        TextView min = text(d.min + "°", 12, MUTED, false);
        min.setGravity(Gravity.END | Gravity.CENTER_VERTICAL);
        r.addView(min, new LinearLayout.LayoutParams(dp(30), -2));
        RangeBar bar = new RangeBar(ctx, d.min, d.max, lo, hi, i == 0 && weather != null ? weather.now : Integer.MIN_VALUE);
        LinearLayout.LayoutParams bl = new LinearLayout.LayoutParams(0, dp(6), 1f);
        bl.setMargins(dp(8), 0, dp(8), 0);
        r.addView(bar, bl);
        TextView max = text(d.max + "°", 12, Color.WHITE, false);
        max.setGravity(Gravity.START | Gravity.CENTER_VERTICAL);
        r.addView(max, new LinearLayout.LayoutParams(dp(30), -2));
        return r;
    }

    private static String weekdayOf(String isoDate) {
        try {
            String[] p = isoDate.split("-");
            Calendar c = Calendar.getInstance();
            c.set(Integer.parseInt(p[0]), Integer.parseInt(p[1]) - 1, Integer.parseInt(p[2]));
            int w = c.get(Calendar.DAY_OF_WEEK);
            return w == Calendar.SUNDAY ? "CN" : "T" + w;
        } catch (Exception e) {
            return "";
        }
    }

    /** iPhone-style temperature bar: the day's span on the 10-day scale, coloured cold → hot. */
    private static final class RangeBar extends View {
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final int min, max, lo, hi, now;

        RangeBar(Context c, int min, int max, int lo, int hi, int now) {
            super(c);
            this.min = min; this.max = max; this.lo = lo; this.hi = Math.max(hi, lo + 1); this.now = now;
        }

        @Override protected void onDraw(Canvas cv) {
            float w = getWidth(), h = getHeight(), r = h / 2;
            paint.setShader(null);
            paint.setColor(LINE);
            cv.drawRoundRect(new RectF(0, 0, w, h), r, r, paint);
            float x0 = w * (min - lo) / (hi - lo), x1 = Math.max(x0 + h, w * (max - lo) / (hi - lo));
            paint.setShader(new LinearGradient(x0, 0, x1, 0, tempColor(min), tempColor(max), Shader.TileMode.CLAMP));
            cv.drawRoundRect(new RectF(x0, 0, x1, h), r, r, paint);
            if (now != Integer.MIN_VALUE) {
                paint.setShader(null);
                paint.setColor(Color.WHITE);
                float x = Math.max(r, Math.min(w - r, w * (now - lo) / (hi - lo)));
                cv.drawCircle(x, r, r * 1.1f, paint);
            }
        }

        private static int tempColor(int t) {
            if (t <= 12) return 0xFF60A5FA;
            if (t <= 20) return 0xFF34D399;
            if (t <= 28) return 0xFFFBBF24;
            return 0xFFF97316;
        }
    }

    // ---------- helpers ----------

    private LinearLayout card() {
        LinearLayout l = new LinearLayout(ctx);
        l.setOrientation(LinearLayout.VERTICAL);
        l.setPadding(dp(10), dp(8), dp(10), dp(8));
        GradientDrawable bg = new GradientDrawable();
        bg.setCornerRadius(dp(12));
        bg.setColor(CARD);
        bg.setStroke(dp(1), LINE);
        l.setBackground(bg);
        return l;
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
