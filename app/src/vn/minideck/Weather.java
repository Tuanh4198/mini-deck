package vn.minideck;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Locale;

/**
 * Weather fetched by the phone itself (Open-Meteo, free, no account), so the PC does no work.
 * Only city-level coordinates are sent; nothing identifies the phone.
 */
final class Weather {
    static final String CITY = "Hà Nội";
    static final int DAYS = 10;
    private static final double LAT = 21.03, LON = 105.85;
    private static final String URL_FMT = "https://api.open-meteo.com/v1/forecast?latitude=%.2f&longitude=%.2f"
            + "&current=temperature_2m,weather_code,is_day,apparent_temperature,relative_humidity_2m"
            + "&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max"
            + "&forecast_days=%d&timezone=Asia%%2FHo_Chi_Minh";

    static final class Day {
        final String date; // yyyy-MM-dd
        final int code, min, max, rain;

        Day(String date, int code, int min, int max, int rain) {
            this.date = date; this.code = code; this.min = min; this.max = max; this.rain = rain;
        }
    }

    static final class Data {
        final int now, feels, humidity, code;
        final boolean day;
        final Day[] days;

        Data(int now, int feels, int humidity, int code, boolean day, Day[] days) {
            this.now = now; this.feels = feels; this.humidity = humidity; this.code = code; this.day = day; this.days = days;
        }
    }

    private Weather() {}

    /** Null when offline. Blocking: call off the UI thread. */
    static Data fetch() {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(String.format(Locale.US, URL_FMT, LAT, LON, DAYS)).openConnection();
            c.setConnectTimeout(5000);
            c.setReadTimeout(5000);
            if (c.getResponseCode() != 200) return null;
            String body;
            try (InputStream in = c.getInputStream(); ByteArrayOutputStream out = new ByteArrayOutputStream()) {
                byte[] buf = new byte[4096];
                for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                body = out.toString("UTF-8");
            }
            JSONObject j = new JSONObject(body);
            JSONObject cur = j.getJSONObject("current");
            JSONObject d = j.getJSONObject("daily");
            JSONArray time = d.getJSONArray("time");
            Day[] days = new Day[time.length()];
            for (int i = 0; i < days.length; i++) {
                days[i] = new Day(time.getString(i), d.getJSONArray("weather_code").optInt(i),
                        round(d.getJSONArray("temperature_2m_min").optDouble(i)),
                        round(d.getJSONArray("temperature_2m_max").optDouble(i)),
                        d.getJSONArray("precipitation_probability_max").optInt(i, 0));
            }
            return new Data(round(cur.getDouble("temperature_2m")), round(cur.optDouble("apparent_temperature")),
                    cur.optInt("relative_humidity_2m"), cur.getInt("weather_code"), cur.optInt("is_day", 1) == 1, days);
        } catch (Exception e) {
            return null;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    private static int round(double v) { return (int) Math.round(v); }

    /** WMO weather code to an emoji. */
    static String icon(int code, boolean day) {
        if (code == 0) return day ? "☀️" : "🌙";
        if (code <= 2) return day ? "🌤️" : "☁️";
        if (code == 3) return "☁️";
        if (code <= 48) return "🌫️";
        if (code <= 57) return "🌦️";
        if (code <= 67) return "🌧️";
        if (code <= 77) return "🌨️";
        if (code <= 82) return "🌧️";
        if (code <= 86) return "🌨️";
        return "⛈️";
    }

    /** WMO weather code in plain Vietnamese. */
    static String describe(int code) {
        if (code == 0) return "Trời quang";
        if (code <= 2) return "Ít mây";
        if (code == 3) return "Nhiều mây";
        if (code <= 48) return "Sương mù";
        if (code <= 57) return "Mưa phùn";
        if (code <= 67) return "Mưa";
        if (code <= 77) return "Tuyết";
        if (code <= 82) return "Mưa rào";
        if (code <= 86) return "Mưa tuyết";
        return "Dông";
    }
}
