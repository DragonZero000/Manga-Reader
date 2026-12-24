package io.github.mangareader.app.browser

import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.json.JSONObject
import org.mozilla.geckoview.GeckoResult
import org.mozilla.geckoview.WebExtension
import java.util.concurrent.Executors

/** Статус обозначения наличия для текущей страницы (нативный тулбар и плашка). */
data class AvailabilityStatus(
    val key: String = "",
    val label: String = "",
    val click: String = "card",
    val style: String = "icon_text",
    // Обозначение включено для страницы: иконка в панели видна (контурная без
    // совпадения, заполненная при совпадении).
    val visible: Boolean = false,
    val show: Boolean = false,
)

/**
 * Мост обозначения наличия Android: WebExtension.MessageDelegate принимает
 * сообщения content-скрипта (state/works/open/show), вызовы Go идут через JNI
 * в фоновом потоке — UI-поток не блокируется. Актуальные настройки читаются из
 * Go при каждом запросе, поэтому перезапуск браузера не нужен.
 */
object AvailabilityBridge {
    const val NATIVE_APP = "mangareader"
    const val EXTENSION_ID = "bridge@mangareader.app"
    private const val TAG = "MangaBrowser"

    private val executor = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())

    @Volatile
    private var appContext: Context? = null

    fun init(ctx: Context) {
        if (appContext == null) appContext = ctx.applicationContext
    }

    val delegate = object : WebExtension.MessageDelegate {
        override fun onMessage(
            nativeApp: String,
            message: Any,
            sender: WebExtension.MessageSender,
        ): GeckoResult<Any>? {
            if (nativeApp != NATIVE_APP) return null
            return handleMessage(message)
        }
    }

    /** Обработка сообщения content-скрипта; ответ приходит в главном потоке. */
    fun handleMessage(message: Any?): GeckoResult<Any> {
        val result = GeckoResult<Any>()
        val obj = message as? JSONObject
        if (obj == null) {
            result.complete("{\"ok\":false}")
            return result
        }
        val op = obj.optString("op")
        val key = obj.optString("key")
        executor.execute {
            // GeckoView принимает в ответе MessageDelegate только строку/примитив:
            // JSONObject в нативном callback отвергается, поэтому передаём JSON строкой.
            val out: String = runCatching {
                when (op) {
                    "state" -> GoBridge.nativeAvailabilityState().orEmpty()
                    "works" -> GoBridge.nativeAvailabilityWorks().orEmpty()
                    "open" -> {
                        val ok = key.isNotBlank() && GoBridge.nativeAvailabilityOpen(key)
                        if (ok) showApp()
                        JSONObject().put("ok", ok).toString()
                    }
                    "show" -> {
                        showApp()
                        JSONObject().put("ok", true).toString()
                    }
                    else -> "{\"ok\":false}"
                }
            }.getOrElse { e ->
                Log.w(TAG, "availability message $op", e)
                "{\"ok\":false}"
            }
            main.post { result.complete(out) }
        }
        return result
    }

    /** Статус плашки/бейджа для url; callback — в главном потоке. */
    fun pageStatus(url: String, callback: (AvailabilityStatus) -> Unit) {
        executor.execute {
            val status = runCatching {
                val json = GoBridge.nativeAvailabilityPage(url)
                if (json.isNullOrBlank()) AvailabilityStatus()
                else {
                    val o = JSONObject(json)
                    AvailabilityStatus(
                        key = o.optString("key"),
                        label = o.optString("label"),
                        click = o.optString("click").ifBlank { "card" },
                        style = o.optString("style").ifBlank { "icon_text" },
                        visible = o.optBoolean("visible", false),
                        show = o.optBoolean("show", false),
                    )
                }
            }.getOrElse { e ->
                Log.w(TAG, "availability page", e)
                AvailabilityStatus()
            }
            main.post { callback(status) }
        }
    }

    /** Открыть карточку произведения по ключу (в фоне) и вывести приложение. */
    fun openWork(key: String, callback: (Boolean) -> Unit = {}) {
        if (key.isBlank()) {
            callback(false)
            return
        }
        executor.execute {
            val ok = runCatching { GoBridge.nativeAvailabilityOpen(key) }.getOrDefault(false)
            if (ok) showApp()
            main.post { callback(ok) }
        }
    }

    /** Показать приложение (GoNativeActivity) поверх браузера. */
    fun showApp() {
        main.post {
            val ctx = appContext ?: return@post
            try {
                val act = BrowserEngine.hostActivity?.get()
                val intent = Intent()
                    .setClassName(ctx, "org.golang.app.GoNativeActivity")
                    .addFlags(Intent.FLAG_ACTIVITY_REORDER_TO_FRONT)
                if (act != null) {
                    act.startActivity(intent)
                } else {
                    intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    ctx.startActivity(intent)
                }
            } catch (e: Exception) {
                Log.w(TAG, "showing app", e)
            }
        }
    }
}
