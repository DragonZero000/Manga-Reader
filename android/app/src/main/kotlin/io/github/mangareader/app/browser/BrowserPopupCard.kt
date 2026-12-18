package io.github.mangareader.app.browser

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.text.InputType
import android.text.TextUtils
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.CheckBox
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

/**
 * Универсальная тёмная скруглённая карточка поверх страницы: контекстное
 * меню, выбор из <select>, JS-диалоги, выбор цвета и действия с выделенным
 * текстом. Затемнённая подложка закрывает карточку тапом мимо; системная
 * «Назад» обрабатывается в BrowserActivity.
 */
class BrowserPopupCard(ctx: Context) : FrameLayout(ctx) {
    data class Button(val label: String, val accent: Boolean = false, val onClick: () -> Unit)

    var onDismiss: (() -> Unit)? = null

    private val card = LinearLayout(ctx)
    private var closed = false

    init {
        setBackgroundColor(Color.argb(160, 0, 0, 0))
        isClickable = true
        setOnClickListener { dismiss() }

        card.orientation = LinearLayout.VERTICAL
        card.setBackgroundColor(BG)
        card.background = GradientDrawable().apply {
            setColor(BG)
            cornerRadius = dp(16).toFloat()
        }
        card.setPadding(dp(16), dp(12), dp(16), dp(12))
        card.isClickable = true
        val lp = LayoutParams(MATCH_PARENT, WRAP_CONTENT, Gravity.BOTTOM)
        lp.setMargins(dp(12), dp(12), dp(12), dp(12))
        addView(card, lp)
    }

    fun addHeader(title: String?, message: String? = null) {
        if (!title.isNullOrBlank()) {
            card.addView(TextView(context).apply {
                text = title
                setTextColor(Color.WHITE)
                setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
                typeface = Typeface.DEFAULT_BOLD
                maxLines = 3
                ellipsize = TextUtils.TruncateAt.END
                setPadding(0, 0, 0, dp(4))
            })
        }
        if (!message.isNullOrBlank()) {
            card.addView(TextView(context).apply {
                text = message
                setTextColor(Color.rgb(224, 224, 224))
                setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
                setLineSpacing(0f, 1.1f)
                setPadding(0, 0, 0, dp(8))
            })
        }
    }

    /** Прокручиваемый список строк; возвращает контейнер, куда добавляются строки. */
    fun addScrollList(): LinearLayout {
        val content = LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            layoutParams = LayoutParams(MATCH_PARENT, WRAP_CONTENT)
        }
        val scroll = MaxHeightScrollView(context).apply {
            maxHeight = (resources.displayMetrics.heightPixels * 0.6f).toInt()
            isFillViewport = false
            addView(content)
        }
        card.addView(scroll, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        return content
    }

    fun addRow(
        label: String,
        enabled: Boolean = true,
        selected: Boolean = false,
        onClick: (() -> Unit)? = null,
    ): TextView {
        val row = TextView(context).apply {
            text = label
            gravity = Gravity.CENTER_VERTICAL
            minHeight = dp(48)
            setPadding(dp(8), dp(12), dp(8), dp(12))
            setTextColor(if (selected) ACCENT else Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            if (selected) typeface = Typeface.DEFAULT_BOLD
            alpha = if (enabled) 1f else 0.4f
            isEnabled = enabled
            isClickable = enabled && onClick != null
            if (enabled && onClick != null) {
                val out = TypedValue()
                context.theme.resolveAttribute(android.R.attr.selectableItemBackground, out, true)
                setBackgroundResource(out.resourceId)
                setOnClickListener { onClick() }
            }
        }
        card.addView(row, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        return row
    }

    fun addRow(parent: LinearLayout, label: String, enabled: Boolean = true, selected: Boolean = false, onClick: (() -> Unit)? = null): TextView {
        val row = TextView(context).apply {
            text = label
            gravity = Gravity.CENTER_VERTICAL
            minHeight = dp(48)
            setPadding(dp(8), dp(12), dp(8), dp(12))
            setTextColor(if (selected) ACCENT else Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            if (selected) typeface = Typeface.DEFAULT_BOLD
            alpha = if (enabled) 1f else 0.4f
            isEnabled = enabled
            isClickable = enabled && onClick != null
            if (enabled && onClick != null) {
                val out = TypedValue()
                context.theme.resolveAttribute(android.R.attr.selectableItemBackground, out, true)
                setBackgroundResource(out.resourceId)
                setOnClickListener { onClick() }
            }
        }
        parent.addView(row, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        return row
    }

    fun addDivider(parent: LinearLayout = card) {
        parent.addView(View(context).apply {
            setBackgroundColor(Color.rgb(58, 57, 70))
        }, LinearLayout.LayoutParams(MATCH_PARENT, dp(1)).apply {
            topMargin = dp(4)
            bottomMargin = dp(4)
        })
    }

    fun addSectionLabel(parent: LinearLayout, text: String) {
        parent.addView(TextView(context).apply {
            this.text = text
            setTextColor(Color.LTGRAY)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
            setPadding(dp(8), dp(8), dp(8), dp(2))
        }, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
    }

    fun addCheckboxRow(
        parent: LinearLayout,
        label: String,
        checked: Boolean,
        enabled: Boolean,
        onChange: (Boolean) -> Unit,
    ): CheckBox {
        val box = CheckBox(context).apply {
            text = label
            isChecked = checked
            isEnabled = enabled
            alpha = if (enabled) 1f else 0.4f
            setTextColor(Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            minHeight = dp(48)
            buttonTintList = ColorStateList.valueOf(ACCENT)
            setPadding(dp(4), dp(6), dp(4), dp(6))
            setOnCheckedChangeListener { _, on -> onChange(on) }
        }
        parent.addView(box, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        return box
    }

    fun addInput(
        initial: String = "",
        hint: String? = null,
        inputType: Int = InputType.TYPE_CLASS_TEXT,
    ): EditText {
        val field = EditText(context).apply {
            setSingleLine()
            this.inputType = inputType
            setTextColor(Color.WHITE)
            setHintTextColor(Color.GRAY)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            background = GradientDrawable().apply {
                setColor(FIELD)
                cornerRadius = dp(10).toFloat()
            }
            setPadding(dp(12), dp(10), dp(12), dp(10))
            if (hint != null) setHint(hint)
            setText(initial)
            setSelection(initial.length)
        }
        card.addView(field, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply {
            topMargin = dp(4)
            bottomMargin = dp(8)
        })
        return field
    }

    fun addContent(view: View, topMargin: Int = 0, bottomMargin: Int = 0, height: Int? = null) {
        card.addView(view, LinearLayout.LayoutParams(MATCH_PARENT, if (height != null) dp(height) else WRAP_CONTENT).apply {
            this.topMargin = dp(topMargin)
            this.bottomMargin = dp(bottomMargin)
        })
    }

    fun addButtons(vararg buttons: Button) {
        val row = LinearLayout(context).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.END or Gravity.CENTER_VERTICAL
            setPadding(0, dp(6), 0, 0)
        }
        for (b in buttons) {
            val v = TextView(context).apply {
                text = b.label
                gravity = Gravity.CENTER
                minHeight = dp(48)
                setPadding(dp(14), dp(10), dp(14), dp(10))
                setTextColor(if (b.accent) ACCENT else Color.WHITE)
                setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
                typeface = Typeface.DEFAULT_BOLD
                isClickable = true
                isFocusable = true
                val out = TypedValue()
                context.theme.resolveAttribute(android.R.attr.selectableItemBackgroundBorderless, out, true)
                setBackgroundResource(out.resourceId)
                setOnClickListener { b.onClick() }
            }
            row.addView(v, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT))
        }
        card.addView(row, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
    }

    /** Закрыть карточку (тап мимо, «Назад» или выбор пункта). */
    fun dismiss() {
        if (closed) return
        closed = true
        onDismiss?.invoke()
    }

    fun isClosed(): Boolean = closed

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    /** ScrollView с ограничением высоты, чтобы длинный список прокручивался внутри карточки. */
    private class MaxHeightScrollView(ctx: Context) : ScrollView(ctx) {
        var maxHeight = 0

        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val h = if (maxHeight > 0) MeasureSpec.makeMeasureSpec(maxHeight, MeasureSpec.AT_MOST) else heightMeasureSpec
            super.onMeasure(widthMeasureSpec, h)
        }
    }

    companion object {
        val BG = Color.rgb(28, 27, 34)
        val FIELD = Color.rgb(43, 42, 51)
        val ACCENT = Color.rgb(143, 143, 255)
    }
}
