package vn.minideck;

import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.ColorFilter;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.PixelFormat;
import android.graphics.RectF;
import android.graphics.SweepGradient;
import android.graphics.drawable.Drawable;

/**
 * Button background: dark card, a faint base outline, and a bright gradient streak that travels
 * around the border. The streak's brightness also "breathes" (set from MainActivity's timer).
 */
final class GlowBorder extends Drawable {
    private static final int BASE_ALPHA = 0x30, PRESSED_FILL_ALPHA = 0x33;

    private final int card, accent;
    private final float radius, stroke;
    private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint base = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint streak = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Matrix spin = new Matrix();
    private final RectF box = new RectF();
    private SweepGradient gradient;
    private float angle;
    private boolean pressed;

    GlowBorder(int card, int accent, float radius, float stroke) {
        this.card = card;
        this.accent = accent;
        this.radius = radius;
        this.stroke = stroke;
        base.setStyle(Paint.Style.STROKE);
        base.setStrokeWidth(stroke);
        streak.setStyle(Paint.Style.STROKE);
        streak.setStrokeWidth(stroke * 1.6f);
    }

    /** angle in degrees (where the streak is), glow 0..1 (how bright it is now). */
    void frame(float angle, float glow) {
        this.angle = angle;
        streak.setAlpha((int) (90 + 165 * glow));
        invalidateSelf();
    }

    void setPressed(boolean p) {
        pressed = p;
        invalidateSelf();
    }

    @Override
    protected void onBoundsChange(android.graphics.Rect b) {
        float inset = stroke;
        box.set(b.left + inset, b.top + inset, b.right - inset, b.bottom - inset);
        int clear = accent & 0x00FFFFFF;
        int hot = blendToWhite(accent, 0.55f);
        gradient = new SweepGradient(box.centerX(), box.centerY(),
                new int[] {clear, clear, withAlpha(accent, 0x80), hot, accent, clear},
                new float[] {0f, 0.45f, 0.75f, 0.86f, 0.92f, 1f});
        streak.setShader(gradient);
    }

    @Override
    public void draw(Canvas c) {
        fill.setColor(pressed ? withAlpha(accent, PRESSED_FILL_ALPHA) : card);
        c.drawRoundRect(box, radius, radius, fill);
        base.setColor(pressed ? accent : withAlpha(accent, BASE_ALPHA));
        base.setStrokeWidth(pressed ? stroke * 2 : stroke);
        c.drawRoundRect(box, radius, radius, base);
        if (pressed || gradient == null) return;
        spin.setRotate(angle, box.centerX(), box.centerY());
        gradient.setLocalMatrix(spin);
        c.drawRoundRect(box, radius, radius, streak);
    }

    private static int withAlpha(int color, int alpha) {
        return (color & 0x00FFFFFF) | (alpha << 24);
    }

    private static int blendToWhite(int c, float k) {
        int r = Color.red(c), g = Color.green(c), b = Color.blue(c);
        return Color.rgb(r + (int) ((255 - r) * k), g + (int) ((255 - g) * k), b + (int) ((255 - b) * k));
    }

    @Override public void setAlpha(int alpha) { }

    @Override public void setColorFilter(ColorFilter cf) { }

    @Override public int getOpacity() { return PixelFormat.TRANSLUCENT; }
}
