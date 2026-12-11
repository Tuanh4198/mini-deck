package vn.minideck;

import android.content.Context;
import android.content.SharedPreferences;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/** Persists this phone's id and every PC it has paired with (survives reboots and app updates). */
final class DeckStore {
    static final class Pc {
        final String id, name, key;
        final long lastUsed;
        final List<String> addrs; // direct base URLs (LAN / Tailscale), learned over USB

        Pc(String id, String name, String key, long lastUsed, List<String> addrs) {
            this.id = id; this.name = name; this.key = key; this.lastUsed = lastUsed; this.addrs = addrs;
        }

        Pc withAddrs(List<String> a) { return new Pc(id, name, key, lastUsed, a); }
        Pc usedNow() { return new Pc(id, name, key, System.currentTimeMillis(), addrs); }
    }

    static List<String> toList(JSONArray arr) {
        List<String> out = new ArrayList<>();
        if (arr != null) for (int i = 0; i < arr.length(); i++) out.add(arr.optString(i));
        return out;
    }

    private static final String PREFS = "deck", PHONE_ID = "phoneId", PCS = "pcs";
    private final SharedPreferences prefs;

    DeckStore(Context ctx) {
        prefs = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (!prefs.contains(PHONE_ID)) {
            prefs.edit().putString(PHONE_ID, UUID.randomUUID().toString().replace("-", "")).apply();
        }
    }

    String phoneId() {
        return prefs.getString(PHONE_ID, "");
    }

    synchronized List<Pc> pcs() {
        List<Pc> out = new ArrayList<>();
        try {
            JSONArray arr = new JSONArray(prefs.getString(PCS, "[]"));
            for (int i = 0; i < arr.length(); i++) {
                JSONObject o = arr.getJSONObject(i);
                out.add(new Pc(o.getString("id"), o.optString("name"), o.getString("key"), o.optLong("lastUsed"),
                        toList(o.optJSONArray("addrs"))));
            }
        } catch (Exception ignored) {
            // corrupt prefs: behave as unpaired rather than crash the launcher
        }
        return out;
    }

    Pc find(String pcId) {
        for (Pc p : pcs()) if (p.id.equals(pcId)) return p;
        return null;
    }

    /** Adds or refreshes one PC; every other pairing is kept. */
    synchronized void save(Pc pc) {
        List<Pc> next = new ArrayList<>();
        for (Pc p : pcs()) if (!p.id.equals(pc.id)) next.add(p);
        next.add(pc);
        write(next);
    }

    synchronized void touch(String pcId) {
        Pc p = find(pcId);
        if (p != null) save(p.usedNow());
    }

    synchronized void forget(String pcId) {
        List<Pc> next = new ArrayList<>();
        for (Pc p : pcs()) if (!p.id.equals(pcId)) next.add(p);
        write(next);
    }

    private void write(List<Pc> list) {
        JSONArray arr = new JSONArray();
        try {
            for (Pc p : list) {
                arr.put(new JSONObject().put("id", p.id).put("name", p.name).put("key", p.key)
                        .put("lastUsed", p.lastUsed).put("addrs", new JSONArray(p.addrs)));
            }
        } catch (Exception ignored) {
            return;
        }
        prefs.edit().putString(PCS, arr.toString()).commit();
    }
}
