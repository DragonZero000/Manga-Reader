package io.github.mangareader.app.browser

import io.github.mangareader.app.R
import android.app.Activity
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.widget.Toast
import java.lang.ref.WeakReference
import org.mozilla.geckoview.GeckoResult
import org.mozilla.geckoview.GeckoRuntime
import org.mozilla.geckoview.GeckoRuntimeSettings
import org.mozilla.geckoview.GeckoSession
import org.mozilla.geckoview.StorageController
import org.mozilla.geckoview.WebExtension
import org.mozilla.geckoview.WebExtensionController
import org.mozilla.geckoview.WebResponse

/**
 * Вкладка: сессия движка и её состояние для панели и списка вкладок.
 * session == null — вкладка выгружена: сессия закрыта, процесс контента
 * освобождён, а адрес, история и позиция лежат в state.
 */
class Tab {
    var session: GeckoSession? = null
        internal set
    /** Последнее состояние сессии (история, адрес, прокрутка) для восстановления. */
    var state: GeckoSession.SessionState? = null
        internal set
    /** Идущие загрузки, начатые с этой вкладки: пока > 0, вкладка не выгружается. */
    var downloads = 0
        internal set
    /** Когда вкладка последний раз была активной (elapsedRealtime). */
    var lastUsed = 0L
        internal set
    @Volatile var title = ""
    @Volatile var url = ""
    @Volatile var canGoBack = false
    @Volatile var canGoForward = false
    @Volatile var progress = 100

    val loaded: Boolean get() = session != null
}

/**
 * Запрос страницы, ожидающий ответа: prompt GeckoView и результат, который
 * нужно завершить ровно один раз. Все методы — в главном потоке.
 */
class PromptRequest internal constructor(
    val prompt: GeckoSession.PromptDelegate.BasePrompt,
    private val result: GeckoResult<GeckoSession.PromptDelegate.PromptResponse>,
) {
    private var done = false

    fun complete(response: GeckoSession.PromptDelegate.PromptResponse) {
        if (done) return
        done = true
        result.complete(response)
    }

    /** Отменить запрос (тап мимо, «Назад», уход с экрана): страница не зависает. */
    fun cancel() {
        if (done) {
            Log.w("MangaBrowser", "prompt cancel ignored: already answered")
            return
        }
        done = true
        if (prompt.isComplete) {
            Log.w("MangaBrowser", "prompt cancel ignored: prompt already complete")
            return
        }
        val response: GeckoSession.PromptDelegate.PromptResponse? =
            runCatching { prompt.dismiss() }.getOrElse { e ->
                Log.w("MangaBrowser", "prompt dismiss failed", e)
                return
            }
        if (response != null) {
            result.complete(response)
        } else {
            Log.w("MangaBrowser", "prompt dismiss returned null; result left untouched")
        }
    }
}

/**
 * Движок браузера на процесс: GeckoRuntime, вкладки, расширения, закладки.
 * Экран браузера только подключает активную вкладку, поэтому вкладки
 * сохраняются, пока жив процесс (закрытие экрана, «MangaReader»).
 * Неактивные вкладки выгружаются (enforce): на экране браузера загружены
 * активная и последняя использованная, после ухода с экрана — только
 * активная; выгруженная восстанавливается из сохранённого состояния.
 * Все методы — в главном потоке.
 */
object BrowserEngine {
    private const val TAG = "MangaBrowser"
    private val main = Handler(Looper.getMainLooper())

    /** Экран браузера: обновления для панели и диалоги. */
    interface Listener {
        fun onTabsChanged()
        fun onTabUpdated(tab: Tab)
        fun onInstallPrompt(name: String, permissions: List<String>, sites: Int, decide: (Boolean) -> Unit)
        fun onDownloadStarted()
        fun onBackgroundTabOpened(tab: Tab)
        fun onContextMenu(tab: Tab, element: GeckoSession.ContentDelegate.ContextElement)
        fun onPrompt(tab: Tab, request: PromptRequest)
        fun onSelectionAction(tab: Tab, selection: GeckoSession.SelectionActionDelegate.Selection)
        fun onSelectionHide(tab: Tab)
    }

    private lateinit var app: Context
    private var runtime: GeckoRuntime? = null
    lateinit var bookmarks: BookmarkStore
        private set

    /** Текущий экран браузера (для вывода приложения на передний план из моста). */
    @Volatile
    var hostActivity: WeakReference<Activity>? = null

    // Готовность встроенного расширения обозначения наличия: до неё не создаём
    // вкладки, чтобы content script применился к первой же загруженной странице.
    @Volatile
    private var availabilityReady = false
    private val availabilityActions = mutableListOf<() -> Unit>()

    /** Выполнить action (на главном потоке), когда расширение будет готово. */
    fun whenAvailabilityReady(action: () -> Unit) {
        var runNow = false
        synchronized(availabilityActions) {
            if (availabilityReady) runNow = true else availabilityActions.add(action)
        }
        if (runNow) main.post { runCatching { action() } }
    }

    private fun markAvailabilityReady() {
        val actions: List<() -> Unit>
        synchronized(availabilityActions) {
            if (availabilityReady) return
            availabilityReady = true
            actions = availabilityActions.toList()
            availabilityActions.clear()
        }
        for (action in actions) {
            main.post { runCatching { action() } }
        }
    }

    val tabs = mutableListOf<Tab>()
    var active = -1
        private set
    var settings = BrowserSettings()
    var tree = ""
    var listener: Listener? = null
    /** Экран браузера на переднем плане (BrowserActivity между onStart и onStop). */
    var foreground = false
        private set

    fun init(ctx: Context) {
        if (runtime != null) return
        app = ctx.applicationContext
        AvailabilityBridge.init(app)
        bookmarks = BookmarkStore(app)
        val rt = GeckoRuntime.create(
            app,
            GeckoRuntimeSettings.Builder()
                .preferredColorScheme(GeckoRuntimeSettings.COLOR_SCHEME_DARK)
                .apply { Lang.code.takeIf { it.isNotBlank() }?.let { locales(arrayOf(it)) } }
                .consoleOutput(false)
                .aboutConfigEnabled(false)
                .build(),
        )
        runtime = rt
        val ext = rt.webExtensionController
        // без этого фоновые скрипты расширений не запускаются (спайк S-B3)
        ext.enableExtensionProcessSpawning()
        ext.setPromptDelegate(object : WebExtensionController.PromptDelegate {
            override fun onInstallPromptRequest(
                extension: WebExtension,
                permissions: Array<String>,
                origins: Array<String>,
                dataCollectionPermissions: Array<String>,
            ): GeckoResult<WebExtension.PermissionPromptResponse> {
                val result = GeckoResult<WebExtension.PermissionPromptResponse>()
                val decide = { ok: Boolean -> result.complete(WebExtension.PermissionPromptResponse(ok, false, false)) }
                val l = listener
                if (l == null) decide(false)
                else l.onInstallPrompt(extension.metaData.name ?: extension.id, permissions.toList(), origins.size, decide)
                return result
            }
        })
        // Встроенное расширение обозначения наличия (assets/extensions/mangareader):
        // ставится без подтверждений пользователя; сообщения content-скрипта
        // (runtime.sendNativeMessage) принимает AvailabilityBridge.
        ext.ensureBuiltIn(
            "resource://android/assets/extensions/mangareader/",
            AvailabilityBridge.EXTENSION_ID,
        ).accept(
            { extension ->
                if (extension != null) {
                    extension.setMessageDelegate(AvailabilityBridge.delegate, AvailabilityBridge.NATIVE_APP)
                    Log.i(TAG, "availability extension ready: ${extension.id}")
                }
                markAvailabilityReady()
            },
            { t ->
                Log.w(TAG, "availability extension was not installed", t)
                markAvailabilityReady()
            },
        )
    }

    fun runtime(): GeckoRuntime = runtime ?: error("BrowserEngine.init was not called")

    /**
     * Язык приложения: строки браузера (Lang) и язык движка — Accept-Language
     * и служебные страницы, как в Firefox, где язык страниц по умолчанию
     * следует языку интерфейса. Пусто — язык системы.
     */
    fun setLanguage(code: String) {
        Lang.code = code
        if (code.isNotBlank()) runtime?.settings?.setLocales(arrayOf(code))
    }

    fun activeTab(): Tab? = tabs.getOrNull(active)

    /** Сессия активной вкладки; выгруженная вкладка сначала восстанавливается. */
    fun activeSession(): GeckoSession? = activeTab()?.let { ensureLoaded(it) }

    /** Новая вкладка с адресом (null — домашняя страница). */
    fun newTab(url: String?): Tab {
        val tab = Tab()
        tab.url = url ?: settings.homeUrl()
        tabs += tab
        makeActive(tabs.lastIndex)
        ensureLoaded(tab)
        enforce()
        listener?.onTabsChanged()
        return tab
    }

    /**
     * Фоновая вкладка: адрес известен, но сессия не открывается и страница
     * не загружается, пока пользователь не переключится на неё. Активная
     * вкладка не меняется.
     */
    fun openBackgroundTab(url: String): Tab {
        val tab = Tab()
        tab.url = url
        tabs += tab
        enforce()
        listener?.onTabsChanged()
        listener?.onBackgroundTabOpened(tab)
        return tab
    }

    /**
     * target="_blank"/window.open: новая вкладка в фоне с живой сессией, чтобы
     * window.open() у сайта оставался рабочим. Страница загружается в фоне и
     * остаётся доступной в списке вкладок; активная вкладка не меняется.
     */
    private fun createBackgroundSession(uri: String): GeckoSession {
        val t = Tab()
        t.url = uri
        t.lastUsed = SystemClock.elapsedRealtime()
        val ns = GeckoSession()
        setup(t, ns)
        t.session = ns
        tabs += t
        enforce()
        listener?.onTabsChanged()
        listener?.onBackgroundTabOpened(t)
        return ns
    }

    fun select(i: Int) {
        if (i !in tabs.indices || i == active) return
        makeActive(i)
        ensureLoaded(tabs[i])
        enforce()
        listener?.onTabsChanged()
    }

    fun close(i: Int) {
        if (i !in tabs.indices) return
        val tab = tabs.removeAt(i)
        tab.session?.close()
        tab.session = null
        if (tabs.isEmpty()) {
            active = -1
            newTab(null) // закрыта последняя — новая с домашней страницей
            return
        }
        if (active >= tabs.size || i < active) active = (active - 1).coerceAtLeast(0)
        activeTab()?.lastUsed = SystemClock.elapsedRealtime()
        enforce()
        listener?.onTabsChanged()
    }

    /** Экран браузера показан (true) или скрыт (false): активность вкладок и выгрузка. */
    fun setForeground(on: Boolean) {
        foreground = on
        enforce()
    }

    /**
     * Сессия вкладки: загруженная — как есть, выгруженная — новая сессия из
     * сохранённого состояния (страница загружается заново, история та же).
     */
    fun ensureLoaded(tab: Tab): GeckoSession {
        tab.session?.let { return it }
        val s = GeckoSession()
        setup(tab, s)
        tab.session = s
        s.open(runtime())
        val st = tab.state
        if (st != null) s.restoreState(st) else s.loadUri(tab.url.ifBlank { settings.homeUrl() })
        Log.i(TAG, "tab loaded${if (st != null) " from state" else ""}: ${tab.url}")
        return s
    }

    private fun makeActive(i: Int) {
        val now = SystemClock.elapsedRealtime()
        activeTab()?.lastUsed = now // уходим с неё — она «последняя»
        active = i
        tabs[i].lastUsed = now
    }

    /**
     * Политика выгрузки: активная вкладка загружена всегда; на экране
     * браузера — ещё последняя использованная; вкладки с загрузками не
     * трогаются. Активна (отрисовка, высокий приоритет) только показанная.
     */
    fun enforce() {
        val cur = activeTab()
        val keep = mutableSetOf<Tab>()
        cur?.let { keep += it }
        if (foreground) {
            tabs.filter { it !== cur && it.loaded }.maxByOrNull { it.lastUsed }?.let { keep += it }
        }
        for (tab in tabs) {
            if (tab !in keep && tab.downloads == 0) unload(tab)
            val s = tab.session ?: continue
            if (!s.isOpen) continue // сессию из onNewSession откроет GeckoView; enforce повторит attach()
            val shown = tab === cur && foreground
            s.setActive(shown)
            s.setPriorityHint(if (shown) GeckoSession.PRIORITY_HIGH else GeckoSession.PRIORITY_DEFAULT)
        }
    }

    /** Выгрузить вкладку: состояние остаётся в tab.state, сессия закрывается. */
    private fun unload(tab: Tab) {
        val s = tab.session ?: return
        tab.session = null
        s.close()
        Log.i(TAG, "tab unloaded: ${tab.url}")
    }

    /** Процесс вкладки завершён системой или упал: вкладка — выгруженная. */
    private fun lost(tab: Tab, session: GeckoSession, why: String) {
        if (session !== tab.session) return
        Log.w(TAG, "tab process $why: ${tab.url}")
        tab.session = null
        runCatching { session.close() }
        if (tab === activeTab() && foreground) listener?.onTabsChanged() // экран восстановит её
    }

    private fun setup(tab: Tab, s: GeckoSession) {
        s.navigationDelegate = object : GeckoSession.NavigationDelegate {
            override fun onLocationChange(
                session: GeckoSession,
                url: String?,
                perms: MutableList<GeckoSession.PermissionDelegate.ContentPermission>,
                hasUserGesture: Boolean,
            ) {
                if (session !== tab.session) return
                tab.url = url.orEmpty()
                listener?.onTabUpdated(tab)
            }

            override fun onCanGoBack(session: GeckoSession, canGoBack: Boolean) {
                if (session !== tab.session) return
                tab.canGoBack = canGoBack
                listener?.onTabUpdated(tab)
            }

            override fun onLoadError(
                session: GeckoSession,
                uri: String?,
                error: org.mozilla.geckoview.WebRequestError,
            ): GeckoResult<String>? {
                Log.w(TAG, "load error $uri: category=${error.category} code=${error.code} msg=${error.message}")
                return null
            }

            override fun onCanGoForward(session: GeckoSession, canGoForward: Boolean) {
                if (session !== tab.session) return
                tab.canGoForward = canGoForward
                listener?.onTabUpdated(tab)
            }

            // target=_blank, window.open — фоновая вкладка с живой сессией
            override fun onNewSession(session: GeckoSession, uri: String): GeckoResult<GeckoSession> {
                val result = GeckoResult<GeckoSession>()
                main.post {
                    if (session !== tab.session || !foreground || listener == null) {
                        result.complete(null)
                        return@post
                    }
                    result.complete(createBackgroundSession(uri))
                }
                return result
            }
        }
        s.contentDelegate = object : GeckoSession.ContentDelegate {
            override fun onTitleChange(session: GeckoSession, title: String?) {
                if (session !== tab.session) return
                tab.title = title.orEmpty()
                listener?.onTabUpdated(tab)
            }

            override fun onCloseRequest(session: GeckoSession) {
                if (session === tab.session) close(tabs.indexOf(tab))
            }

            override fun onKill(session: GeckoSession) = lost(tab, session, "killed by the system")

            override fun onCrash(session: GeckoSession) = lost(tab, session, "crashed")

            override fun onContextMenu(
                session: GeckoSession,
                screenX: Int,
                screenY: Int,
                element: GeckoSession.ContentDelegate.ContextElement,
            ) {
                main.post {
                    if (session !== tab.session || !foreground) return@post
                    listener?.onContextMenu(tab, element)
                }
            }

            // всё, что движок отдаёт на скачивание: ссылка, перенаправление, POST, blob
            override fun onExternalResponse(session: GeckoSession, response: WebResponse) {
                val type = response.headers.entries.firstOrNull { it.key.equals("Content-Type", true) }?.value.orEmpty()
                if (type.startsWith("application/x-xpinstall") || response.uri.substringBefore('?').endsWith(".xpi")) {
                    response.body?.close()
                    install(response.uri)
                    return
                }
                listener?.onDownloadStarted()
                // пока идёт загрузка, вкладку не выгружаем: поток ответа — из её сессии
                tab.downloads++
                DownloadManager.start(app, response, tab.url, tree) {
                    main.post {
                        tab.downloads--
                        enforce()
                    }
                }
            }
        }
        s.progressDelegate = object : GeckoSession.ProgressDelegate {
            override fun onProgressChange(session: GeckoSession, progress: Int) {
                if (session !== tab.session) return
                tab.progress = progress
                listener?.onTabUpdated(tab)
            }

            override fun onPageStop(session: GeckoSession, success: Boolean) {
                if (session !== tab.session) return
                listener?.onTabUpdated(tab)
            }

            // свежее состояние — для восстановления после выгрузки
            override fun onSessionStateChange(session: GeckoSession, sessionState: GeckoSession.SessionState) {
                if (session === tab.session) tab.state = sessionState
            }
        }
        s.promptDelegate = object : GeckoSession.PromptDelegate {
            override fun onChoicePrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.ChoicePrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onAlertPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.AlertPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onTextPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.TextPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onButtonPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.ButtonPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onBeforeUnloadPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.BeforeUnloadPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onRepostConfirmPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.RepostConfirmPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onPopupPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.PopupPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onFilePrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.FilePrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onDateTimePrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.DateTimePrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            override fun onColorPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.ColorPrompt,
            ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> = routePrompt(tab, session, prompt)

            // Неподдерживаемые запросы сразу отклоняются, чтобы страница не ждала ответа.
            override fun onAuthPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.AuthPrompt,
            ) = rejectPrompt(prompt)

            override fun onFolderUploadPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.FolderUploadPrompt,
            ) = rejectPrompt(prompt)

            override fun onWebAuthnRelatedOriginPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.WebAuthnRelatedOriginPrompt,
            ) = rejectPrompt(prompt)

            override fun onRedirectPrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.RedirectPrompt,
            ) = rejectPrompt(prompt)

            override fun onSharePrompt(
                session: GeckoSession,
                prompt: GeckoSession.PromptDelegate.SharePrompt,
            ) = rejectPrompt(prompt)

            override fun onLoginSave(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.AutocompleteRequest<org.mozilla.geckoview.Autocomplete.LoginSaveOption>,
            ) = rejectPrompt(request)

            override fun onAddressSave(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.AutocompleteRequest<org.mozilla.geckoview.Autocomplete.AddressSaveOption>,
            ) = rejectPrompt(request)

            override fun onRequestCertificate(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.CertificateRequest,
            ) = rejectPrompt(request)

            override fun onCreditCardSave(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.AutocompleteRequest<org.mozilla.geckoview.Autocomplete.CreditCardSaveOption>,
            ) = rejectPrompt(request)

            override fun onLoginSelect(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.AutocompleteRequest<org.mozilla.geckoview.Autocomplete.LoginSelectOption>,
            ) = rejectPrompt(request)

            override fun onSelectIdentityCredentialProvider(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.IdentityCredential.ProviderSelectorPrompt,
            ) = rejectPrompt(request)

            override fun onSelectIdentityCredentialAccount(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.IdentityCredential.AccountSelectorPrompt,
            ) = rejectPrompt(request)

            override fun onShowPrivacyPolicyIdentityCredential(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.IdentityCredential.PrivacyPolicyPrompt,
            ) = rejectPrompt(request)

            override fun onCreditCardSelect(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.AutocompleteRequest<org.mozilla.geckoview.Autocomplete.CreditCardSelectOption>,
            ) = rejectPrompt(request)

            override fun onAddressSelect(
                session: GeckoSession,
                request: GeckoSession.PromptDelegate.AutocompleteRequest<org.mozilla.geckoview.Autocomplete.AddressSelectOption>,
            ) = rejectPrompt(request)
        }
        s.selectionActionDelegate = object : GeckoSession.SelectionActionDelegate {
            override fun onShowActionRequest(
                session: GeckoSession,
                selection: GeckoSession.SelectionActionDelegate.Selection,
            ) {
                main.post {
                    if (session !== tab.session || !foreground || listener == null) {
                        runCatching { selection.hide() }
                        return@post
                    }
                    runCatching { listener?.onSelectionAction(tab, selection) }
                        .onFailure { runCatching { selection.hide() } }
                }
            }

            override fun onHideAction(session: GeckoSession, reason: Int) {
                main.post {
                    if (session !== tab.session) return@post
                    listener?.onSelectionHide(tab)
                }
            }
        }
    }

    /** Показать поддерживаемый prompt в BrowserActivity или отменить, если экрана нет. */
    private fun routePrompt(
        tab: Tab,
        session: GeckoSession,
        prompt: GeckoSession.PromptDelegate.BasePrompt,
    ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> {
        val result = GeckoResult<GeckoSession.PromptDelegate.PromptResponse>()
        main.post {
            if (session !== tab.session || !foreground || listener == null) {
                cancelPrompt(prompt, result)
                return@post
            }
            runCatching { listener?.onPrompt(tab, PromptRequest(prompt, result)) }
                .onFailure { cancelPrompt(prompt, result) }
        }
        return result
    }

    /** Неподдерживаемый запрос: отклонить в главном потоке. */
    private fun rejectPrompt(
        prompt: GeckoSession.PromptDelegate.BasePrompt,
    ): GeckoResult<GeckoSession.PromptDelegate.PromptResponse> {
        val result = GeckoResult<GeckoSession.PromptDelegate.PromptResponse>()
        main.post { cancelPrompt(prompt, result) }
        return result
    }

    private fun cancelPrompt(
        prompt: GeckoSession.PromptDelegate.BasePrompt,
        result: GeckoResult<GeckoSession.PromptDelegate.PromptResponse>,
    ) {
        if (prompt.isComplete) {
            Log.w(TAG, "cancelPrompt ignored: prompt already complete")
            return
        }
        val response: GeckoSession.PromptDelegate.PromptResponse? =
            runCatching { prompt.dismiss() }.getOrElse { e ->
                Log.w(TAG, "cancelPrompt: dismiss failed", e)
                return
            }
        if (response != null) {
            result.complete(response)
        } else {
            Log.w(TAG, "cancelPrompt: dismiss returned null; result left untouched")
        }
    }

    private fun install(uri: String) {
        runtime().webExtensionController.install(uri).accept(
            { e -> toast(Lang.str(app, R.string.ext_installed, e?.metaData?.name ?: "")) },
            { t -> Log.w(TAG, "installing extension $uri", t); toast(Lang.str(app, R.string.ext_install_failed)) },
        )
    }

    /** Очистка: «cookies» — cookies, данные сайтов, кэш; «history» — история вкладок и список загрузок. */
    fun clearData(kinds: List<String>) {
        var flags = 0L
        if ("cookies" in kinds) flags = flags or StorageController.ClearFlags.COOKIES or
            StorageController.ClearFlags.DOM_STORAGES or StorageController.ClearFlags.ALL_CACHES or
            StorageController.ClearFlags.AUTH_SESSIONS
        if ("history" in kinds) {
            // загруженные — средствами движка; у выгруженных история в состоянии
            tabs.forEach { t -> t.session?.purgeHistory() ?: run { t.state = null } }
            DownloadManager.clearFinished()
        }
        if (flags == 0L) {
            toast(Lang.str(app, R.string.cleared))
            return
        }
        runtime().storageController.clearData(flags).accept(
            { toast(Lang.str(app, R.string.cleared)) },
            { t -> Log.w(TAG, "clearing", t); toast(Lang.str(app, R.string.clear_failed, t?.message ?: "")) },
        )
    }

    fun toast(text: String) {
        main.post { Toast.makeText(app, text, Toast.LENGTH_SHORT).show() }
    }
}
