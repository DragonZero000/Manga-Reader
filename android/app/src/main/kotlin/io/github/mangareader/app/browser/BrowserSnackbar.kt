package io.github.mangareader.app.browser

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.os.Handler
import android.os.Looper
import android.util.TypedValue
import android.view.Gravity
import android.view.MotionEvent
import android.view.VelocityTracker
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.LinearLayout
import android.widget.TextView
import io.github.mangareader.app.R
import kotlin.math.abs
import kotlin.math.max

/**
 * Снекбар фоновой вкладки: тёмная плашка «Новая вкладка открыта» с кнопкой
 * «Перейти». Автоскрывается примерно через 4 секунды; свайп вниз/влево/вправо
 * закрывает, свайп вверх переключает на целевую вкладку при включённой
 * настройке (иначе просто закрывает). Тап по телу плашки ничего не делает.
 */
class BrowserSnackbar(ctx: Context) : LinearLayout(ctx) {
    private val handler = Handler(Looper.getMainLooper())
    private val message = TextView(ctx)
    private val action = TextView(ctx)
    private var target: Tab? = null

    private val touchSlop = ViewConfiguration.get(ctx).scaledTouchSlop
    private var downX = 0f
    private var downY = 0f
    private var dragging = false
    private var velocity: VelocityTracker? = null

    private val hideRunnable = Runnable {
        if (visibility != View.VISIBLE) return@Runnable
        animateOut(0f, dp(16).toFloat()) { hide() }
    }

    init {
        orientation = HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        setBackgroundColor(Color.TRANSPARENT)
        background = GradientDrawable().apply {
            setColor(BG)
            cornerRadius = dp(14).toFloat()
        }
        elevation = dp(6).toFloat()
        setPadding(dp(16), dp(10), dp(8), dp(10))
        isClickable = true
        // тап по телу плашки не должен ничего делать
        setOnClickListener { }
        visibility = View.GONE

        message.setTextColor(Color.WHITE)
        message.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
        message.setSingleLine(true)
        addView(message, LayoutParams(0, WRAP_CONTENT, 1f))

        action.apply {
            setTextColor(BrowserPopupCard.ACCENT)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
            typeface = Typeface.DEFAULT_BOLD
            gravity = Gravity.CENTER
            minHeight = dp(44)
            setPadding(dp(14), dp(8), dp(14), dp(8))
            isClickable = true
            isFocusable = true
            val out = TypedValue()
            context.theme.resolveAttribute(android.R.attr.selectableItemBackgroundBorderless, out, true)
            setBackgroundResource(out.resourceId)
            setOnClickListener { openTab(target) }
        }
        addView(action, LayoutParams(WRAP_CONTENT, WRAP_CONTENT))
        updateStrings()
    }

    fun updateStrings() {
        message.text = Lang.str(context, R.string.new_tab_opened)
        action.text = Lang.str(context, R.string.go)
    }

    /** Показать/обновить цель: новая фоновая вкладка перезапускает таймер. */
    fun show(tab: Tab) {
        target = tab
        updateStrings()
        animate().cancel()
        alpha = 1f
        translationX = 0f
        translationY = 0f
        visibility = View.VISIBLE
        handler.removeCallbacks(hideRunnable)
        handler.postDelayed(hideRunnable, AUTO_HIDE_MS)
    }

    fun hide() {
        handler.removeCallbacks(hideRunnable)
        animate().cancel()
        visibility = View.GONE
        alpha = 1f
        translationX = 0f
        translationY = 0f
        target = null
    }

    fun targetTab(): Tab? = target

    private fun openTab(tab: Tab?) {
        if (tab == null) {
            hide()
            return
        }
        val idx = BrowserEngine.tabs.indexOf(tab)
        hide()
        if (idx >= 0) BrowserEngine.select(idx)
    }

    // --- жесты ---

    override fun onInterceptTouchEvent(ev: MotionEvent): Boolean {
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downX = ev.rawX
                downY = ev.rawY
                dragging = false
                velocity?.recycle()
                velocity = VelocityTracker.obtain().also { it.addMovement(ev) }
                return false
            }
            MotionEvent.ACTION_MOVE -> {
                velocity?.addMovement(ev)
                if (!dragging) {
                    val dx = ev.rawX - downX
                    val dy = ev.rawY - downY
                    if (abs(dx) > touchSlop || abs(dy) > touchSlop) {
                        dragging = true
                        parent?.requestDisallowInterceptTouchEvent(true)
                        return true
                    }
                }
                return dragging
            }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                dragging = false
                return false
            }
        }
        return dragging
    }

    override fun onTouchEvent(ev: MotionEvent): Boolean {
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downX = ev.rawX
                downY = ev.rawY
                dragging = false
                velocity?.recycle()
                velocity = VelocityTracker.obtain().also { it.addMovement(ev) }
                return true
            }
            MotionEvent.ACTION_MOVE -> {
                velocity?.addMovement(ev)
                val dx = ev.rawX - downX
                val dy = ev.rawY - downY
                if (!dragging && (abs(dx) > touchSlop || abs(dy) > touchSlop)) dragging = true
                if (dragging) {
                    translationX = dx
                    translationY = dy
                    val fade = max(abs(dx) / (width.coerceAtLeast(1) * 1.5f), abs(dy) / (height.coerceAtLeast(1) * 2f))
                    alpha = (1f - fade).coerceIn(0.35f, 1f)
                }
                return true
            }
            MotionEvent.ACTION_UP -> {
                val vt = velocity
                vt?.addMovement(ev)
                vt?.computeCurrentVelocity(1000)
                val vx = vt?.xVelocity ?: 0f
                val vy = vt?.yVelocity ?: 0f
                vt?.recycle()
                velocity = null
                parent?.requestDisallowInterceptTouchEvent(false)
                if (!dragging) {
                    performClick()
                    return true
                }
                dragging = false
                handleRelease(ev.rawX - downX, ev.rawY - downY, vx, vy)
                return true
            }
            MotionEvent.ACTION_CANCEL -> {
                velocity?.recycle()
                velocity = null
                dragging = false
                parent?.requestDisallowInterceptTouchEvent(false)
                animateReturn()
                return true
            }
        }
        return super.onTouchEvent(ev)
    }

    override fun performClick(): Boolean {
        super.performClick()
        return true
    }

    private fun handleRelease(dx: Float, dy: Float, vx: Float, vy: Float) {
        val threshold = dp(48).toFloat()
        val velThreshold = dp(350).toFloat()
        val up = max(-dy / threshold, -vy / velThreshold)
        val down = max(dy / threshold, vy / velThreshold)
        val left = max(-dx / threshold, -vx / velThreshold)
        val right = max(dx / threshold, vx / velThreshold)
        var dir = 0
        var best = 1f
        if (up >= best) {
            dir = 1
            best = up
        }
        if (down > best) {
            dir = 2
            best = down
        }
        if (left > best) {
            dir = 3
            best = left
        }
        if (right > best) {
            dir = 4
            best = right
        }
        when (dir) {
            1 -> {
                val t = target
                animateOut(0f, -height.toFloat()) {
                    hide()
                    if (BrowserEngine.settings.swipeUp) openTab(t)
                }
            }
            2 -> animateOut(0f, height.toFloat()) { hide() }
            3 -> animateOut(-width.toFloat(), 0f) { hide() }
            4 -> animateOut(width.toFloat(), 0f) { hide() }
            else -> animateReturn()
        }
    }

    private fun animateReturn() {
        animate().translationX(0f).translationY(0f).alpha(1f).setDuration(150).start()
    }

    private fun animateOut(tx: Float, ty: Float, then: () -> Unit) {
        handler.removeCallbacks(hideRunnable)
        animate().cancel()
        animate()
            .translationX(tx)
            .translationY(ty)
            .alpha(0f)
            .setDuration(150)
            .withEndAction {
                hide()
                then()
            }
            .start()
    }

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    companion object {
        const val AUTO_HIDE_MS = 4000L
        val BG = Color.rgb(43, 42, 51)
    }
}
