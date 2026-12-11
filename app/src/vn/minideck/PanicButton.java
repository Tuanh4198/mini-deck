package vn.minideck;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RadialGradient;
import android.graphics.Shader;
import android.view.MotionEvent;
import android.view.View;

/**
 * Movie-style emergency button: yellow housing with black hazard stripes, dark collar and a glossy
 * red mushroom cap that sinks while held. Drawn only from shapes, no card or outline around it.
 */
final class PanicButton extends View {
    private static final int YELLOW = 0xFFFACC15, BLACK = 0xFF111111, COLLAR = 0xFF1F2937;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path ring = new Path();
    private boolean down;

    PanicButton(Context c) {
        super(c);
        setClickable(true);
    }

    @Override public boolean onTouchEvent(MotionEvent e) {
        int a = e.getActionMasked();
        if (a == MotionEvent.ACTION_DOWN) { down = true; invalidate(); }
        if (a == MotionEvent.ACTION_UP || a == MotionEvent.ACTION_CANCEL) { down = false; invalidate(); }
        return super.onTouchEvent(e);
    }

    @Override protected void onDraw(Canvas cv) {
        float cx = getWidth() / 2f, cy = getHeight() / 2f;
        float r = Math.min(cx, cy) * 0.94f;
        paint.setShader(null);

        // soft drop shadow under the housing
        paint.setColor(0x66000000);
        cv.drawCircle(cx, cy + r * 0.05f, r, paint);

        // hazard ring: yellow with black diagonal stripes, clipped to the annulus
        paint.setColor(YELLOW);
        cv.drawCircle(cx, cy, r, paint);
        ring.reset();
        ring.setFillType(Path.FillType.EVEN_ODD);
        ring.addCircle(cx, cy, r, Path.Direction.CW);
        ring.addCircle(cx, cy, r * 0.76f, Path.Direction.CW);
        cv.save();
        cv.clipPath(ring);
        cv.rotate(-45, cx, cy);
        paint.setColor(BLACK);
        float band = r * 0.16f;
        for (float x = cx - 2 * r; x < cx + 2 * r; x += 2 * band) {
            cv.drawRect(x, cy - 2 * r, x + band, cy + 2 * r, paint);
        }
        cv.restore();
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(r * 0.03f);
        paint.setColor(BLACK);
        cv.drawCircle(cx, cy, r - r * 0.015f, paint);
        paint.setStyle(Paint.Style.FILL);

        // dark collar the cap sits in
        paint.setColor(COLLAR);
        cv.drawCircle(cx, cy, r * 0.76f, paint);
        paint.setShader(new RadialGradient(cx, cy, r * 0.7f, 0xFF000000, 0xFF374151, Shader.TileMode.CLAMP));
        cv.drawCircle(cx, cy, r * 0.70f, paint);

        // red mushroom cap: raised with a shadow, sinks and darkens while pressed
        float capR = down ? r * 0.58f : r * 0.62f;
        float lift = down ? 0 : r * 0.04f;
        paint.setShader(null);
        paint.setColor(0x99000000);
        cv.drawCircle(cx, cy + r * 0.05f, capR, paint);
        int light = down ? 0xFFE04545 : 0xFFFF7A7A, mid = down ? 0xFFB91C1C : 0xFFE11D2A, dark = 0xFF6B0F12;
        paint.setShader(new RadialGradient(cx - capR * 0.3f, cy - lift - capR * 0.35f, capR * 1.35f,
                new int[] {light, mid, dark}, new float[] {0f, 0.55f, 1f}, Shader.TileMode.CLAMP));
        cv.drawCircle(cx, cy - lift, capR, paint);

        // gloss highlight
        paint.setShader(null);
        paint.setColor(down ? 0x33FFFFFF : 0x66FFFFFF);
        cv.save();
        cv.rotate(-30, cx, cy - lift);
        cv.drawOval(cx - capR * 0.55f, cy - lift - capR * 0.78f, cx + capR * 0.15f, cy - lift - capR * 0.38f, paint);
        cv.restore();
    }
}
