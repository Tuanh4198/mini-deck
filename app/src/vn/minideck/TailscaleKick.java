package vn.minideck;

import android.content.BroadcastReceiver;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.os.SystemClock;

/** Ra lệnh cho Tailscale bật VPN (app Deck chạy kiosk, người dùng không mở được Tailscale). */
public class TailscaleKick extends BroadcastReceiver {
    private static final String PKG = "com.tailscale.ipn";
    private static final long MIN_GAP_MS = 30000L;
    private static long lastKick = Long.MIN_VALUE;

    public static synchronized void connect(Context ctx) {
        long now = SystemClock.elapsedRealtime();
        if (lastKick != Long.MIN_VALUE && now - lastKick < MIN_GAP_MS) {
            return;
        }
        lastKick = now;
        try {
            Intent i = new Intent("com.tailscale.ipn.CONNECT_VPN");
            i.setComponent(new ComponentName(PKG, PKG + ".IPNReceiver"));
            ctx.sendBroadcast(i);
        } catch (RuntimeException ignored) {
            // Tailscale chưa cài hoặc bị chặn: bỏ qua, không làm sập app.
        }
    }

    @Override
    public void onReceive(Context ctx, Intent intent) {
        if (Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction())) {
            connect(ctx);
        }
    }
}
