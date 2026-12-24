package io.github.mangareader.app.browser

import android.content.Context
import android.os.Handler
import android.os.Looper

// Связь с Go-частью (internal/mobilebrowser). Go открывает браузер Intent'ом
// и вызывает clearData через загрузчик классов приложения; Kotlin сообщает о
// загрузках через nativeOnDownloaded — реализация в libmangareader.so
// (загружена GoNativeActivity через System.loadLibrary).
object GoBridge {
    /** Файл rel (путь относительно папки библиотеки) скачан со страницы page. */
    @JvmStatic
    external fun nativeOnDownloaded(rel: String, page: String)

    /** Состояние обозначения наличия: JSON {version, settings}. */
    @JvmStatic
    external fun nativeAvailabilityState(): String?

    /** Снимок индекса наличия: JSON {version, urls, titles, keys}. */
    @JvmStatic
    external fun nativeAvailabilityWorks(): String?

    /** Состояние плашки/бейджа для адреса url: JSON {key, label, click, show}. */
    @JvmStatic
    external fun nativeAvailabilityPage(url: String): String?

    /** Открыть карточку произведения по ключу из текущего индекса. */
    @JvmStatic
    external fun nativeAvailabilityOpen(key: String): Boolean

    /** Очистка данных браузера: kinds — «cookies», «history» через запятую. */
    @JvmStatic
    fun clearData(ctx: Context, kinds: String) {
        val app = ctx.applicationContext
        Handler(Looper.getMainLooper()).post {
            BrowserEngine.init(app)
            BrowserEngine.clearData(kinds.split(",").map { it.trim() }.filter { it.isNotEmpty() })
        }
    }
}
