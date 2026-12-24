package io.github.mangareader.app.browser

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.app.DatePickerDialog
import android.app.TimePickerDialog
import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.MediaStore
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.util.Log
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.GridLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.ScrollView
import android.widget.Switch
import android.widget.TextView
import androidx.core.content.FileProvider
import io.github.mangareader.app.R
import io.github.mangareader.app.Share
import org.mozilla.geckoview.AllowOrDeny
import org.mozilla.geckoview.GeckoSession
import org.mozilla.geckoview.GeckoView
import org.mozilla.geckoview.WebExtension
import org.mozilla.geckoview.WebExtensionController
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.lang.ref.WeakReference
import java.net.HttpURLConnection
import java.net.URL
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.YearMonth
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.WeekFields
import java.util.Locale

/**
 * Экран браузера поверх читалки (та же задача приложения). Показывает
 * активную вкладку BrowserEngine; «MangaReader» и «Назад» на первой странице
 * возвращают в читалку, вкладки при этом сохраняются (неактивные —
 * выгружаются движком и восстанавливаются при показе).
 */
class BrowserActivity : Activity(), BrowserEngine.Listener, BrowserToolbar.Actions {
    private lateinit var gecko: GeckoView
    private lateinit var toolbar: BrowserToolbar
    private lateinit var snackbar: BrowserSnackbar
    private lateinit var overlayView: FrameLayout
    private lateinit var availabilityPlate: LinearLayout
    private lateinit var availabilityPlateIcon: ImageView
    private lateinit var availabilityPlateText: TextView
    private var availabilityPlateBg: GradientDrawable? = null
    private var toolbarTop = false
    private var attached: GeckoSession? = null // сессия, подключённая к виду
    private var activeTabRef: Tab? = null

    // Обозначение наличия текущей страницы: приходит из Go через JNI.
    private var availabilityKey = ""
    private var availabilityLabel = ""
    private var availabilityClick = "card"
    private var availabilityStyle = "icon_text"
    // availableVisible — иконка в панели видна (обозначение включено для
    // страницы и сайт не в чёрном списке); availabilityShown — есть
    // совпадение с библиотекой (заполненная иконка и плашка).
    private var availabilityVisible = false
    private var availabilityShown = false
    private var availabilityToken = 0
    private var lastAvailabilityUrl = ""
    private var availabilityUrl = ""
    private val uiHandler = Handler(Looper.getMainLooper())
    private val availabilityTicker = object : Runnable {
        override fun run() {
            refreshAvailability()
            uiHandler.postDelayed(this, 1000)
        }
    }

    // Очередь всплывающих карточек: одновременно показывается одна.
    private inner class UiTask(
        val cancelAction: () -> Unit,
        val showAction: (close: (Boolean) -> Unit) -> Unit,
    ) {
        var finished = false

        fun cancel() {
            if (finished) return
            finished = true
            runCatching { cancelAction() }
        }

        fun finish() {
            finished = true
        }
    }

    private var popupCard: BrowserPopupCard? = null
    private var currentTask: UiTask? = null
    private val cardQueue = ArrayDeque<UiTask>()
    private var selectionTask: UiTask? = null

    // Системный выборщик файла или камера для <input type="file">.
    private var pendingFileRequest: PromptRequest? = null
    private var filePickerActive = false
    private var captureActive = false
    private var pendingCaptureFile: File? = null
    private var pendingCaptureUri: Uri? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // язык — до движка и панели: из него строки интерфейса и язык страниц
        BrowserSettings.parse(intent?.getStringExtra("settings"))?.let { Lang.code = it.lang }
        BrowserEngine.init(this)
        gecko = GeckoView(this)
        toolbar = BrowserToolbar(this).also { it.actions = this }
        snackbar = BrowserSnackbar(this)
        window.statusBarColor = BrowserToolbar.BG
        window.navigationBarColor = BrowserToolbar.BG
        apply(intent, created = true)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        apply(intent, created = false)
    }

    /** Настройки, папка и адрес из Intent читалки. */
    private fun apply(intent: Intent?, created: Boolean) {
        BrowserSettings.parse(intent?.getStringExtra("settings"))?.let {
            BrowserEngine.settings = it
            BrowserEngine.setLanguage(it.lang)
        }
        intent?.getStringExtra("tree")?.takeIf { it.isNotBlank() }?.let { BrowserEngine.tree = it }
        if (created || toolbarTop != BrowserEngine.settings.toolbarTop) layout()
        snackbar.updateStrings()
        scheduleOpenFromIntent()
    }

    /**
     * Открыть вкладку из Intent, когда встроенное расширение готово (без
     * перезагрузки страницы после старта). Если расширение уже готово —
     * вкладка создаётся сразу.
     */
    private fun scheduleOpenFromIntent() {
        BrowserEngine.whenAvailabilityReady {
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                openFromIntent()
            }
        }
    }

    private fun openFromIntent() {
        val cur = intent
        val url = cur?.getStringExtra("url").orEmpty()
        when {
            url.isNotBlank() -> BrowserEngine.newTab(url)
            BrowserEngine.tabs.isEmpty() -> BrowserEngine.newTab(null)
        }
        // адрес обработан: при пересоздании экрана не открывать его снова
        cur?.removeExtra("url")
    }

    private fun layout() {
        toolbarTop = BrowserEngine.settings.toolbarTop
        val oldCard = popupCard
        detach(gecko)
        detach(toolbar)
        detach(snackbar)
        oldCard?.let { detach(it) }

        val root = FrameLayout(this).apply {
            fitsSystemWindows = true
            setBackgroundColor(BrowserToolbar.BG)
        }
        val content = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(BrowserToolbar.BG)
        }
        val web = LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f)
        val bar = LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT)
        if (toolbarTop) {
            content.addView(toolbar, bar)
            content.addView(gecko, web)
        } else {
            content.addView(gecko, web)
            content.addView(toolbar, bar)
        }
        overlayView = FrameLayout(this)
        root.addView(content, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        root.addView(overlayView, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))

        val lp = FrameLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT, Gravity.BOTTOM)
        lp.setMargins(dp(12), 0, dp(12), dp(12))
        overlayView.addView(snackbar, lp)
        availabilityPlate = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(10), dp(8), dp(10), dp(8))
            availabilityPlateBg = GradientDrawable().apply {
                setColor(Color.rgb(22, 163, 74))
                cornerRadius = dp(10).toFloat()
            }
            background = availabilityPlateBg
            visibility = View.GONE
            isClickable = true
            isFocusable = true
            setOnClickListener { handleAvailabilityClick() }
        }
        availabilityPlateIcon = ImageView(this).apply {
            setImageResource(R.drawable.ic_availability_filled)
            scaleType = ImageView.ScaleType.CENTER_INSIDE
        }
        availabilityPlate.addView(availabilityPlateIcon, LinearLayout.LayoutParams(dp(20), dp(20)))
        availabilityPlateText = TextView(this).apply {
            setTextColor(Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
            typeface = Typeface.DEFAULT_BOLD
            setSingleLine()
        }
        val plateTextLp = LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginStart = dp(6) }
        availabilityPlate.addView(availabilityPlateText, plateTextLp)
        val plateLp = FrameLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT, Gravity.END or Gravity.BOTTOM)
        plateLp.setMargins(dp(12), 0, dp(12), dp(12))
        overlayView.addView(availabilityPlate, plateLp)
        if (oldCard != null && !oldCard.isClosed()) {
            overlayView.addView(oldCard, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        }
        setContentView(root)
        overlayView.post {
            positionSnackbar()
            positionAvailabilityPlate()
        }
        applyAvailabilityView()
    }

    private fun positionAvailabilityPlate() {
        if (!::availabilityPlate.isInitialized) return
        val lp = availabilityPlate.layoutParams as? FrameLayout.LayoutParams ?: return
        lp.gravity = Gravity.END or Gravity.BOTTOM
        lp.rightMargin = dp(12)
        lp.bottomMargin = if (BrowserEngine.settings.toolbarTop) dp(16) else toolbar.height + dp(12)
        availabilityPlate.layoutParams = lp
    }

    private fun detach(view: View) {
        (view.parent as? ViewGroup)?.removeView(view)
    }

    private fun positionSnackbar() {
        val lp = snackbar.layoutParams as? FrameLayout.LayoutParams ?: return
        lp.gravity = Gravity.BOTTOM
        lp.bottomMargin = if (BrowserEngine.settings.toolbarTop) dp(12) else toolbar.height + dp(8)
        snackbar.layoutParams = lp
    }

    override fun onStart() {
        super.onStart()
        BrowserEngine.hostActivity = WeakReference(this)
        BrowserEngine.listener = this
        DownloadManager.onChange = null
        BrowserEngine.setForeground(true)
        activeTabRef = null
        attach()
        refreshAvailability()
        uiHandler.removeCallbacks(availabilityTicker)
        uiHandler.postDelayed(availabilityTicker, 1000)
    }

    override fun onStop() {
        uiHandler.removeCallbacks(availabilityTicker)
        clearCards()
        if (!filePickerActive && !captureActive) {
            pendingFileRequest?.cancel()
            pendingFileRequest = null
            clearPendingCapture(deleteFile = true)
        }
        snackbar.hide()
        BrowserEngine.listener = null
        gecko.releaseSession()
        attached = null
        activeTabRef = null
        // «MangaReader», «Назад», сворачивание: активная — неактивна, остальные выгружаются
        BrowserEngine.setForeground(false)
        super.onStop()
    }

    override fun onDestroy() {
        uiHandler.removeCallbacks(availabilityTicker)
        pendingFileRequest?.cancel()
        pendingFileRequest = null
        clearPendingCapture(deleteFile = true)
        if (::overlayView.isInitialized) clearCards()
        if (::snackbar.isInitialized) snackbar.hide()
        super.onDestroy()
    }

    /**
     * Подключить активную вкладку к виду: выгруженная сначала
     * восстанавливается (сессию из onNewSession движок открывает сам).
     */
    private fun attach() {
        val tab = BrowserEngine.activeTab() ?: return
        if (activeTabRef == null) activeTabRef = tab
        val s = BrowserEngine.ensureLoaded(tab)
        if (s !== attached) {
            if (!s.isOpen) {
                gecko.postDelayed({ attach() }, 50)
                return
            }
            gecko.releaseSession()
            gecko.setSession(s)
            attached = s
            BrowserEngine.enforce() // сессия открыта — активность и приоритет
        }
        refresh()
    }

    /** Строка на языке приложения. */
    private fun s(id: Int, vararg args: Any): String = Lang.str(this, id, *args)

    private fun refresh() {
        val tab = BrowserEngine.activeTab()
        val url = tab?.url.orEmpty()
        if (url != lastAvailabilityUrl) {
            lastAvailabilityUrl = url
            refreshAvailability()
        }
        toolbar.show(
            tab,
            BrowserEngine.tabs.size,
            tab != null && BrowserEngine.bookmarks.contains(tab.url),
            availabilityVisible,
            availabilityShown,
        )
        applyAvailabilityView()
    }

    /** Обновить обозначение наличия текущей страницы (адрес → Go через JNI). */
    private fun refreshAvailability() {
        val url = BrowserEngine.activeTab()?.url.orEmpty()
        if (url != availabilityUrl) {
            availabilityUrl = url
            applyAvailability(AvailabilityStatus())
        }
        val token = ++availabilityToken
        if (!url.startsWith("http://") && !url.startsWith("https://")) {
            applyAvailability(AvailabilityStatus())
            return
        }
        AvailabilityBridge.pageStatus(url) { status ->
            if (token == availabilityToken) applyAvailability(status)
        }
    }

    private fun applyAvailability(status: AvailabilityStatus) {
        availabilityKey = status.key
        availabilityLabel = status.label.ifBlank { s(R.string.availability_in_library) }
        availabilityClick = status.click.ifBlank { "card" }
        availabilityStyle = status.style.ifBlank { "icon_text" }
        availabilityVisible = status.visible
        availabilityShown = status.show && availabilityKey.isNotBlank()
        refreshVisibilityOnly()
    }

    /** Перерисовать бейдж и плашку без нового запроса к Go. */
    private fun refreshVisibilityOnly() {
        toolbar.show(
            BrowserEngine.activeTab(),
            BrowserEngine.tabs.size,
            BrowserEngine.activeTab()?.let { BrowserEngine.bookmarks.contains(it.url) } == true,
            availabilityVisible,
            availabilityShown,
        )
        applyAvailabilityView()
    }

    private fun applyAvailabilityView() {
        if (!::availabilityPlate.isInitialized) return
        if (availabilityShown) {
            val iconOnly = availabilityStyle == "icon"
            availabilityPlateText.text = availabilityLabel
            availabilityPlateText.visibility = if (iconOnly) View.GONE else View.VISIBLE
            if (iconOnly) {
                // «только значок»: без зелёного овала/плашки, остаётся лишь иконка
                availabilityPlate.background = null
                availabilityPlate.setPadding(dp(2), dp(2), dp(2), dp(2))
            } else {
                availabilityPlate.background = availabilityPlateBg
                availabilityPlate.setPadding(dp(10), dp(8), dp(10), dp(8))
            }
            availabilityPlate.visibility = View.VISIBLE
            positionAvailabilityPlate()
        } else {
            availabilityPlate.visibility = View.GONE
        }
    }

    /** Клик по плашке или бейджу текущей страницы. */
    private fun handleAvailabilityClick() {
        if (!availabilityShown || availabilityKey.isBlank()) return
        if (availabilityClick == "app") {
            showReader()
            return
        }
        AvailabilityBridge.openWork(availabilityKey)
    }

    // --- BrowserEngine.Listener ---

    override fun onTabsChanged() = runOnUiThread {
        val cur = BrowserEngine.activeTab()
        val prev = activeTabRef
        if (prev != null && prev !== cur) {
            clearCards()
            snackbar.hide()
        }
        val snackTarget = snackbar.targetTab()
        if (snackTarget != null && !BrowserEngine.tabs.contains(snackTarget)) {
            snackbar.hide()
        }
        activeTabRef = cur
        attach()
    }

    override fun onTabUpdated(tab: Tab) = runOnUiThread { if (tab === BrowserEngine.activeTab()) refresh() }

    override fun onBackgroundTabOpened(tab: Tab) = runOnUiThread {
        if (tab === BrowserEngine.activeTab() || !BrowserEngine.tabs.contains(tab)) return@runOnUiThread
        snackbar.updateStrings()
        snackbar.show(tab)
        snackbar.post { positionSnackbar() }
    }

    override fun onContextMenu(tab: Tab, element: GeckoSession.ContentDelegate.ContextElement) = runOnUiThread {
        if (tab !== BrowserEngine.activeTab()) return@runOnUiThread
        val linkUri = element.linkUri?.takeIf { it.isNotBlank() }
        val imageUri = element.srcUri?.takeIf { it.isNotBlank() }
        val media = element.type == GeckoSession.ContentDelegate.ContextElement.TYPE_VIDEO ||
            element.type == GeckoSession.ContentDelegate.ContextElement.TYPE_AUDIO
        val hasImage = !media && (
            element.type == GeckoSession.ContentDelegate.ContextElement.TYPE_IMAGE ||
                (element.type == GeckoSession.ContentDelegate.ContextElement.TYPE_NONE && imageUri != null)
            )
        if (linkUri == null && !hasImage) return@runOnUiThread

        val task = UiTask({}) { close ->
            presentCard(close) { card, _ ->
                val title = linkUri ?: imageUri ?: element.altText?.takeIf { it.isNotBlank() }
                card.addHeader(title)
                val list = card.addScrollList()
                if (linkUri != null) {
                    card.addRow(list, s(R.string.ctx_open_new_tab)) {
                        close(false)
                        BrowserEngine.openBackgroundTab(linkUri)
                    }
                    card.addRow(list, s(R.string.ctx_copy_link)) {
                        close(false)
                        copyText(s(R.string.clip_link), linkUri)
                    }
                    card.addRow(list, s(R.string.ctx_copy_link_text)) {
                        close(false)
                        copyText(s(R.string.clip_link), element.linkText.orEmpty())
                    }
                }
                if (linkUri != null && hasImage) card.addDivider(list)
                if (hasImage) {
                    val image = imageUri
                    card.addRow(list, s(R.string.ctx_open_image_new_tab), enabled = image != null) {
                        close(false)
                        if (image != null) BrowserEngine.openBackgroundTab(image)
                    }
                    card.addRow(list, s(R.string.ctx_copy_image_address), enabled = image != null) {
                        close(false)
                        if (image != null) copyText(s(R.string.clip_image), image)
                    }
                    card.addRow(list, s(R.string.ctx_copy_image), enabled = image != null) {
                        close(false)
                        if (image != null) copyImage(image)
                    }
                }
            }
        }
        // Контекстное меню закрывает предыдущую карточку и показывается сразу.
        cardQueue.addFirst(task)
        if (currentTask != null) dismissCurrentCard(true) else showNextCard()
    }

    override fun onPrompt(tab: Tab, request: PromptRequest) = runOnUiThread {
        if (tab !== BrowserEngine.activeTab()) {
            request.cancel()
            return@runOnUiThread
        }
        when (val prompt = request.prompt) {
            is GeckoSession.PromptDelegate.ChoicePrompt -> showChoicePrompt(prompt, request)
            is GeckoSession.PromptDelegate.AlertPrompt -> showAlertPrompt(prompt, request)
            is GeckoSession.PromptDelegate.TextPrompt -> showTextPrompt(prompt, request)
            is GeckoSession.PromptDelegate.ButtonPrompt -> showButtonPrompt(prompt, request)
            is GeckoSession.PromptDelegate.BeforeUnloadPrompt -> showBeforeUnloadPrompt(prompt, request)
            is GeckoSession.PromptDelegate.RepostConfirmPrompt -> showRepostPrompt(prompt, request)
            // Автоматические popup-запросы без жеста пользователя блокируем,
            // как обычный popup-blocker; пользовательский window.open идёт через onNewSession.
            is GeckoSession.PromptDelegate.PopupPrompt -> {
                request.complete(prompt.confirm(AllowOrDeny.DENY))
            }
            is GeckoSession.PromptDelegate.FilePrompt -> showFilePrompt(prompt, request)
            is GeckoSession.PromptDelegate.DateTimePrompt -> showDateTimePrompt(prompt, request)
            is GeckoSession.PromptDelegate.ColorPrompt -> showColorPrompt(prompt, request)
            else -> request.cancel()
        }
    }

    override fun onSelectionAction(
        tab: Tab,
        selection: GeckoSession.SelectionActionDelegate.Selection,
    ) = runOnUiThread {
        if (tab !== BrowserEngine.activeTab()) {
            runCatching { selection.hide() }
            return@runOnUiThread
        }
        val text = selection.text.orEmpty()
        val editable = (selection.flags and GeckoSession.SelectionActionDelegate.FLAG_IS_EDITABLE) != 0
        fun available(action: String): Boolean =
            runCatching { selection.isActionAvailable(action) }.getOrDefault(false)
        val canCut = editable && available(GeckoSession.SelectionActionDelegate.ACTION_CUT)
        val canCopy = available(GeckoSession.SelectionActionDelegate.ACTION_COPY)
        val canPaste = editable && (
            available(GeckoSession.SelectionActionDelegate.ACTION_PASTE) ||
                available(GeckoSession.SelectionActionDelegate.ACTION_PASTE_AS_PLAIN_TEXT)
            )
        val canSelectAll = editable && available(GeckoSession.SelectionActionDelegate.ACTION_SELECT_ALL)
        if (editable && !canCut && !canCopy && !canPaste && !canSelectAll) {
            runCatching { selection.hide() }
            return@runOnUiThread
        }
        if (!editable && text.isEmpty()) {
            runCatching { selection.hide() }
            return@runOnUiThread
        }
        val task = UiTask({ runCatching { selection.hide() } }) { close ->
            presentCard(close) { card, _ ->
                if (editable) {
                    if (canCut) card.addRow(s(R.string.cut)) {
                        runCatching { selection.cut() }
                        runCatching { selection.hide() }
                        close(false)
                    }
                    if (canCopy) card.addRow(s(R.string.copy)) {
                        runCatching { selection.copy() }
                            .onFailure { if (text.isNotEmpty()) copyText(s(R.string.clip_selection), text) }
                        runCatching { selection.hide() }
                        close(false)
                    }
                    if (canPaste) card.addRow(s(R.string.paste)) {
                        runCatching {
                            if (available(GeckoSession.SelectionActionDelegate.ACTION_PASTE)) selection.paste()
                            else selection.pasteAsPlainText()
                        }
                        runCatching { selection.hide() }
                        close(false)
                    }
                    if (canSelectAll) card.addRow(s(R.string.select_all)) {
                        runCatching { selection.selectAll() }
                        close(false)
                    }
                } else {
                    card.addRow(s(R.string.copy)) {
                        runCatching { selection.copy() }
                            .onFailure { copyText(s(R.string.clip_selection), text) }
                        runCatching { selection.hide() }
                        close(false)
                    }
                    card.addRow(s(R.string.share)) {
                        Share.shareText(this@BrowserActivity, s(R.string.share_chooser), text)
                        runCatching { selection.hide() }
                        close(false)
                    }
                }
            }
        }
        selectionTask = task
        enqueueTask(task)
    }

    override fun onSelectionHide(tab: Tab) = runOnUiThread {
        if (tab !== BrowserEngine.activeTab()) return@runOnUiThread
        val task = selectionTask ?: return@runOnUiThread
        selectionTask = null
        task.finished = true
        if (currentTask === task) closeCard(task, false) else cardQueue.remove(task)
    }

    override fun onInstallPrompt(name: String, permissions: List<String>, sites: Int, decide: (Boolean) -> Unit) = runOnUiThread {
        val perms = buildList {
            addAll(permissions)
            if (sites > 0) add(s(R.string.ext_perm_sites, sites))
        }.joinToString("\n• ", prefix = "• ")
        AlertDialog.Builder(this)
            .setTitle(s(R.string.ext_add_title, name))
            .setMessage(s(R.string.ext_add_message, perms))
            .setPositiveButton(s(R.string.add)) { _, _ -> decide(true) }
            .setNegativeButton(s(R.string.cancel)) { _, _ -> decide(false) }
            .setOnCancelListener { decide(false) }
            .show()
    }

    override fun onDownloadStarted() = runOnUiThread {
        // уведомление о загрузке (Android 13+ спрашивает разрешение); загрузка идёт и без него
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        }
    }

    // --- очередь карточек ---

    private fun enqueueCard(cancelAction: () -> Unit, show: (close: (Boolean) -> Unit) -> Unit) {
        enqueueTask(UiTask(cancelAction, show))
    }

    private fun enqueueTask(task: UiTask) {
        cardQueue.addLast(task)
        if (currentTask == null) showNextCard()
    }

    private fun showNextCard() {
        if (currentTask != null) return
        val task = cardQueue.removeFirstOrNull() ?: return
        currentTask = task
        runCatching { task.showAction { cancelled -> closeCard(task, cancelled) } }
            .onFailure {
                Log.w(TAG, "showing popup card", it)
                closeCard(task, true)
            }
    }

    private fun presentCard(close: (Boolean) -> Unit, build: (BrowserPopupCard, (Boolean) -> Unit) -> Unit) {
        val card = BrowserPopupCard(this)
        card.onDismiss = { close(true) }
        overlayView.addView(card, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        popupCard = card
        build(card, close)
    }

    private fun closeCard(task: UiTask, cancelled: Boolean) {
        if (currentTask !== task) return
        currentTask = null
        if (cancelled) task.cancel() else task.finish()
        if (selectionTask === task) selectionTask = null
        popupCard?.let { card ->
            if (card.parent != null) overlayView.removeView(card)
        }
        popupCard = null
        showNextCard()
    }

    private fun dismissCurrentCard(cancelled: Boolean = true) {
        val card = popupCard
        if (card != null && !card.isClosed()) {
            card.dismiss()
            return
        }
        val task = currentTask ?: return
        closeCard(task, cancelled)
    }

    private fun clearCards() {
        cardQueue.forEach { it.cancel() }
        cardQueue.clear()
        selectionTask = null
        val task = currentTask
        currentTask = null
        if (task != null) task.cancel()
        popupCard?.let { card ->
            if (card.parent != null) overlayView.removeView(card)
        }
        popupCard = null
    }

    // --- контекстное меню и буфер обмена ---

    private fun copyText(label: String, text: String) {
        val cm = getSystemService(ClipboardManager::class.java)
        cm.setPrimaryClip(ClipData.newPlainText(label, text))
        BrowserEngine.toast(s(R.string.copied))
    }

    private fun copyImage(url: String) {
        val pageUrl = BrowserEngine.activeTab()?.url.orEmpty()
        val appCtx = applicationContext
        Thread {
            try {
                val file = downloadImage(appCtx, url, pageUrl)
                val uri = FileProvider.getUriForFile(appCtx, appCtx.packageName + ".fileprovider", file)
                runOnUiThread {
                    val cm = getSystemService(ClipboardManager::class.java)
                    cm.setPrimaryClip(ClipData.newUri(contentResolver, s(R.string.clip_image), uri))
                    BrowserEngine.toast(s(R.string.copied))
                }
            } catch (e: Exception) {
                Log.w(TAG, "copy image $url", e)
                runOnUiThread { BrowserEngine.toast(s(R.string.copy_image_failed)) }
            }
        }.start()
    }

    private fun downloadImage(ctx: Context, url: String, referer: String): File {
        val parsed = URL(url)
        if (parsed.protocol != "http" && parsed.protocol != "https") throw IOException("unsupported scheme")
        val conn = (parsed.openConnection() as HttpURLConnection).apply {
            connectTimeout = 15_000
            readTimeout = 20_000
            instanceFollowRedirects = true
            setRequestProperty(
                "User-Agent",
                "Mozilla/5.0 (Android 11; Mobile; rv:156.0) Gecko/156.0 Firefox/156.0",
            )
            if (referer.isNotBlank()) setRequestProperty("Referer", referer)
        }
        try {
            val code = conn.responseCode
            if (code !in 200..299) throw IOException("HTTP $code")
            val contentType = conn.contentType?.substringBefore(';')?.trim()?.lowercase(Locale.US).orEmpty()
            val mime = contentType.ifBlank { guessImageMime(parsed.path) }
            if (!mime.startsWith("image/")) throw IOException("not an image: $contentType")
            val ext = extensionForMime(mime) ?: extensionForMime(guessImageMime(parsed.path)) ?: "jpg"
            val dir = File(ctx.cacheDir, "browser_images").apply { mkdirs() }
            val cutoff = System.currentTimeMillis() - 24 * 60 * 60 * 1000L
            dir.listFiles()?.forEach { f -> if (f.isFile && f.lastModified() < cutoff) f.delete() }
            val file = File(dir, "image_${System.currentTimeMillis()}.$ext")
            conn.inputStream.use { input ->
                FileOutputStream(file).use { out -> input.copyTo(out, 64 * 1024) }
            }
            if (file.length() == 0L) {
                file.delete()
                throw IOException("empty image")
            }
            return file
        } finally {
            conn.disconnect()
        }
    }

    private fun guessImageMime(path: String?): String {
        val ext = path?.substringAfterLast('.', "")?.lowercase(Locale.US).orEmpty()
        return when (ext) {
            "png" -> "image/png"
            "jpg", "jpeg" -> "image/jpeg"
            "gif" -> "image/gif"
            "webp" -> "image/webp"
            "bmp" -> "image/bmp"
            "svg" -> "image/svg+xml"
            "avif" -> "image/avif"
            else -> "image/jpeg"
        }
    }

    private fun extensionForMime(mime: String): String? = when (mime.lowercase(Locale.US)) {
        "image/png" -> "png"
        "image/jpeg", "image/jpg" -> "jpg"
        "image/gif" -> "gif"
        "image/webp" -> "webp"
        "image/bmp" -> "bmp"
        "image/svg+xml" -> "svg"
        "image/avif" -> "avif"
        else -> null
    }

    // --- JS-диалоги, <select>, пикеры ---

    private data class ChoiceRowItem(
        val choice: GeckoSession.PromptDelegate.ChoicePrompt.Choice?,
        val label: String,
        val header: Boolean,
        val separator: Boolean,
    )

    private fun flattenChoices(
        choices: Array<GeckoSession.PromptDelegate.ChoicePrompt.Choice>,
        out: MutableList<ChoiceRowItem>,
    ) {
        for (c in choices) {
            if (c.separator) {
                out.add(ChoiceRowItem(null, "", false, true))
                continue
            }
            val items = c.items
            if (items != null && items.isNotEmpty()) {
                val label = c.label.orEmpty()
                if (label.isNotBlank()) out.add(ChoiceRowItem(null, label, true, false))
                flattenChoices(items, out)
            } else {
                out.add(ChoiceRowItem(c, c.label.orEmpty(), false, false))
            }
        }
    }

    private fun showChoicePrompt(
        prompt: GeckoSession.PromptDelegate.ChoicePrompt,
        request: PromptRequest,
    ) {
        val items = mutableListOf<ChoiceRowItem>()
        flattenChoices(prompt.choices, items)
        if (prompt.type == GeckoSession.PromptDelegate.ChoicePrompt.Type.MULTIPLE) {
            val selected = mutableSetOf<GeckoSession.PromptDelegate.ChoicePrompt.Choice>()
            items.forEach { item ->
                val c = item.choice
                if (c != null && c.selected) selected.add(c)
            }
            enqueueCard({ request.cancel() }) { close ->
                presentCard(close) { card, _ ->
                    card.addHeader(prompt.title, prompt.message)
                    val list = card.addScrollList()
                    for (item in items) {
                        when {
                            item.separator -> card.addDivider(list)
                            item.header -> card.addSectionLabel(list, item.label)
                            else -> {
                                val c = item.choice ?: continue
                                card.addCheckboxRow(list, item.label, c.selected, !c.disabled) { on ->
                                    if (on) selected.add(c) else selected.remove(c)
                                }
                            }
                        }
                    }
                    card.addButtons(
                        BrowserPopupCard.Button(s(R.string.cancel)) { close(true) },
                        BrowserPopupCard.Button(s(R.string.done), accent = true) {
                            val chosen = items
                                .mapNotNull { it.choice }
                                .filter { selected.contains(it) }
                                .toTypedArray()
                            request.complete(prompt.confirm(chosen))
                            close(false)
                        },
                    )
                }
            }
        } else {
            enqueueCard({ request.cancel() }) { close ->
                presentCard(close) { card, _ ->
                    card.addHeader(prompt.title, prompt.message)
                    val list = card.addScrollList()
                    for (item in items) {
                        when {
                            item.separator -> card.addDivider(list)
                            item.header -> card.addSectionLabel(list, item.label)
                            else -> {
                                val c = item.choice ?: continue
                                card.addRow(list, item.label, enabled = !c.disabled, selected = c.selected) {
                                    request.complete(prompt.confirm(c))
                                    close(false)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    private fun showAlertPrompt(prompt: GeckoSession.PromptDelegate.AlertPrompt, request: PromptRequest) {
        enqueueCard({ request.cancel() }) { close ->
            presentCard(close) { card, _ ->
                card.addHeader(prompt.title, prompt.message)
                card.addButtons(
                    BrowserPopupCard.Button(s(R.string.ok), accent = true) {
                        request.complete(prompt.dismiss())
                        close(false)
                    },
                )
            }
        }
    }

    private fun showTextPrompt(prompt: GeckoSession.PromptDelegate.TextPrompt, request: PromptRequest) {
        enqueueCard({ request.cancel() }) { close ->
            presentCard(close) { card, _ ->
                card.addHeader(prompt.title, prompt.message)
                val input = card.addInput(prompt.defaultValue.orEmpty())
                card.addButtons(
                    BrowserPopupCard.Button(s(R.string.cancel)) { close(true) },
                    BrowserPopupCard.Button(s(R.string.ok), accent = true) {
                        request.complete(prompt.confirm(input.text.toString()))
                        close(false)
                    },
                )
            }
        }
    }

    private fun showButtonPrompt(prompt: GeckoSession.PromptDelegate.ButtonPrompt, request: PromptRequest) {
        val negative = {
            request.complete(prompt.confirm(GeckoSession.PromptDelegate.ButtonPrompt.Type.NEGATIVE))
        }
        enqueueCard(negative) { close ->
            presentCard(close) { card, _ ->
                card.addHeader(prompt.title, prompt.message)
                card.addButtons(
                    BrowserPopupCard.Button(s(R.string.cancel)) {
                        negative()
                        close(false)
                    },
                    BrowserPopupCard.Button(s(R.string.ok), accent = true) {
                        request.complete(prompt.confirm(GeckoSession.PromptDelegate.ButtonPrompt.Type.POSITIVE))
                        close(false)
                    },
                )
            }
        }
    }

    private fun showBeforeUnloadPrompt(
        prompt: GeckoSession.PromptDelegate.BeforeUnloadPrompt,
        request: PromptRequest,
    ) {
        val deny = { request.complete(prompt.confirm(AllowOrDeny.DENY)) }
        enqueueCard(deny) { close ->
            presentCard(close) { card, _ ->
                card.addHeader(prompt.title, s(R.string.leave_page_message))
                card.addButtons(
                    BrowserPopupCard.Button(s(R.string.stay)) {
                        deny()
                        close(false)
                    },
                    BrowserPopupCard.Button(s(R.string.leave), accent = true) {
                        request.complete(prompt.confirm(AllowOrDeny.ALLOW))
                        close(false)
                    },
                )
            }
        }
    }

    private fun showRepostPrompt(
        prompt: GeckoSession.PromptDelegate.RepostConfirmPrompt,
        request: PromptRequest,
    ) {
        val deny = { request.complete(prompt.confirm(AllowOrDeny.DENY)) }
        enqueueCard(deny) { close ->
            presentCard(close) { card, _ ->
                card.addHeader(prompt.title, s(R.string.repost_confirm_message))
                card.addButtons(
                    BrowserPopupCard.Button(s(R.string.cancel)) {
                        deny()
                        close(false)
                    },
                    BrowserPopupCard.Button(s(R.string.continue_action), accent = true) {
                        request.complete(prompt.confirm(AllowOrDeny.ALLOW))
                        close(false)
                    },
                )
            }
        }
    }

    private fun clearPendingCapture(deleteFile: Boolean) {
        if (deleteFile) {
            pendingCaptureFile?.let { file -> runCatching { if (file.exists()) file.delete() } }
        }
        pendingCaptureFile = null
        pendingCaptureUri = null
        captureActive = false
    }

    private fun showFilePrompt(prompt: GeckoSession.PromptDelegate.FilePrompt, request: PromptRequest) {
        if (prompt.type == GeckoSession.PromptDelegate.FilePrompt.Type.FOLDER ||
            pendingFileRequest != null || filePickerActive || captureActive
        ) {
            request.cancel()
            return
        }
        if (prompt.capture != GeckoSession.PromptDelegate.FilePrompt.Capture.NONE &&
            launchCameraCapture(prompt, request)
        ) {
            return
        }
        launchDocumentPicker(prompt, request)
    }

    /** Снимок через камеру во временный файл кэша; false — камера недоступна, нужен запасной выборщик. */
    private fun launchCameraCapture(
        prompt: GeckoSession.PromptDelegate.FilePrompt,
        request: PromptRequest,
    ): Boolean {
        val dir = File(cacheDir, "camera").apply { mkdirs() }
        val cutoff = System.currentTimeMillis() - 24 * 60 * 60 * 1000L
        dir.listFiles()?.forEach { f -> if (f.isFile && f.lastModified() < cutoff) f.delete() }
        val file = File(dir, "capture_${System.currentTimeMillis()}.jpg")
        val uri = try {
            FileProvider.getUriForFile(this, packageName + ".fileprovider", file)
        } catch (e: Exception) {
            Log.w(TAG, "camera uri", e)
            file.delete()
            return false
        }
        val intent = Intent(MediaStore.ACTION_IMAGE_CAPTURE).apply {
            putExtra(MediaStore.EXTRA_OUTPUT, uri)
            clipData = ClipData.newRawUri(s(R.string.clip_image), uri)
            addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION or Intent.FLAG_GRANT_READ_URI_PERMISSION)
            when (prompt.capture) {
                GeckoSession.PromptDelegate.FilePrompt.Capture.USER -> {
                    putExtra("android.intent.extra.USE_FRONT_CAMERA", true)
                    putExtra("android.intent.extras.CAMERA_FACING", 1)
                }
                GeckoSession.PromptDelegate.FilePrompt.Capture.ENVIRONMENT -> {
                    putExtra("android.intent.extra.USE_FRONT_CAMERA", false)
                    putExtra("android.intent.extras.CAMERA_FACING", 0)
                }
            }
        }
        if (intent.resolveActivity(packageManager) == null) {
            Log.w(TAG, "camera app not found")
            file.delete()
            return false
        }
        pendingFileRequest = request
        pendingCaptureFile = file
        pendingCaptureUri = uri
        captureActive = true
        return try {
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQUEST_CAPTURE)
            true
        } catch (e: ActivityNotFoundException) {
            Log.w(TAG, "camera activity not found", e)
            pendingFileRequest = null
            clearPendingCapture(deleteFile = true)
            false
        } catch (e: Exception) {
            Log.w(TAG, "camera launch failed", e)
            pendingFileRequest = null
            clearPendingCapture(deleteFile = true)
            false
        }
    }

    private fun launchDocumentPicker(
        prompt: GeckoSession.PromptDelegate.FilePrompt,
        request: PromptRequest,
    ) {
        val mimes = prompt.mimeTypes?.filter { it.isNotBlank() }.orEmpty()
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            type = when {
                mimes.isEmpty() || mimes.any { it == "*/*" } -> "*/*"
                mimes.size == 1 -> mimes[0]
                else -> "*/*"
            }
            if (mimes.size > 1 && !mimes.any { it == "*/*" }) {
                putExtra(Intent.EXTRA_MIME_TYPES, mimes.toTypedArray())
            }
            if (prompt.type == GeckoSession.PromptDelegate.FilePrompt.Type.MULTIPLE) {
                putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
            }
        }
        pendingFileRequest = request
        filePickerActive = true
        try {
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQUEST_FILE)
        } catch (e: Exception) {
            Log.w(TAG, "file picker", e)
            pendingFileRequest = null
            filePickerActive = false
            request.cancel()
        }
    }

    @Deprecated("Activity result")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQUEST_CAPTURE) {
            val request = pendingFileRequest
            val file = pendingCaptureFile
            val uri = pendingCaptureUri
            pendingFileRequest = null
            clearPendingCapture(deleteFile = false)
            val prompt = request?.prompt as? GeckoSession.PromptDelegate.FilePrompt
            if (request == null || prompt == null) {
                runCatching { file?.delete() }
                request?.cancel()
                return
            }
            if (resultCode != RESULT_OK || file == null || uri == null || !file.exists() || file.length() == 0L) {
                runCatching { file?.delete() }
                request.cancel()
                return
            }
            // Захват всегда возвращает один файл, даже для FilePrompt.Type.MULTIPLE.
            // GeckoView FilePrompt умеет читать file:// (content:// FileProvider без
            // колонки _data он не резолвит), поэтому странице отдаём путь к снимку.
            val response = runCatching { prompt.confirm(this, Uri.fromFile(file)) }.getOrElse { e ->
                Log.w(TAG, "camera confirm failed", e)
                null
            }
            if (response != null) {
                request.complete(response)
            } else {
                runCatching { file.delete() }
                request.cancel()
            }
            return
        }
        if (requestCode != REQUEST_FILE) return
        val request = pendingFileRequest ?: return
        pendingFileRequest = null
        filePickerActive = false
        val prompt = request.prompt as? GeckoSession.PromptDelegate.FilePrompt
        if (prompt == null) {
            request.cancel()
            return
        }
        if (resultCode != RESULT_OK || data == null) {
            request.cancel()
            return
        }
        val uris = mutableListOf<Uri>()
        val clip = data.clipData
        if (clip != null) {
            for (i in 0 until clip.itemCount) clip.getItemAt(i)?.uri?.let { uris.add(it) }
        }
        data.data?.let { if (uris.isEmpty()) uris.add(it) }
        if (uris.isEmpty()) {
            request.cancel()
            return
        }
        for (uri in uris) {
            runCatching {
                contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
        }
        val response = if (prompt.type == GeckoSession.PromptDelegate.FilePrompt.Type.MULTIPLE) {
            prompt.confirm(this, uris.toTypedArray())
        } else {
            prompt.confirm(this, uris[0])
        }
        request.complete(response)
    }

    private fun showDateTimePrompt(
        prompt: GeckoSession.PromptDelegate.DateTimePrompt,
        request: PromptRequest,
    ) {
        val type = prompt.type
        val title = prompt.title.orEmpty().ifBlank {
            if (type == GeckoSession.PromptDelegate.DateTimePrompt.Type.TIME) s(R.string.pick_time)
            else s(R.string.pick_date)
        }
        var answered = false
        val cancel = {
            if (!answered) {
                answered = true
                request.cancel()
            }
        }
        val showSeconds = (prompt.defaultValue?.length ?: 0) > 5 ||
            (prompt.stepValue != null && prompt.stepValue != "60")

        if (type == GeckoSession.PromptDelegate.DateTimePrompt.Type.TIME) {
            val min = parsePromptTime(prompt.minValue)
            val max = parsePromptTime(prompt.maxValue)
            val (lo, hi) = sanitizeTimeBounds(min, max)
            val initial = clampTime(parsePromptTime(prompt.defaultValue) ?: LocalTime.now(), lo, hi)
            val dialog = TimePickerDialog(
                this,
                android.R.style.Theme_Material_Dialog_Alert,
                { _, hour, minute ->
                    val picked = clampTime(LocalTime.of(hour, minute), lo, hi)
                    val fmt = DateTimeFormatter.ofPattern(
                        if (showSeconds) "HH:mm:ss" else "HH:mm",
                        Locale.US,
                    )
                    answered = true
                    request.complete(prompt.confirm(picked.format(fmt)))
                },
                initial.hour,
                initial.minute,
                true,
            )
            dialog.setTitle(title)
            dialog.setOnCancelListener { cancel() }
            dialog.setOnDismissListener { cancel() }
            dialog.show()
            return
        }

        if (type == GeckoSession.PromptDelegate.DateTimePrompt.Type.DATETIME_LOCAL) {
            val minV = parsePromptDateTime(prompt.minValue)
            val maxV = parsePromptDateTime(prompt.maxValue)
            val initial = parsePromptDateTime(prompt.defaultValue) ?: LocalDateTime.now()
            val loDate = minV?.toLocalDate()
            val hiDate = maxV?.toLocalDate()
            showDatePickerDialog(
                title = title,
                initial = initial.toLocalDate(),
                min = loDate,
                max = hiDate,
                onPicked = { date ->
                    val loTime = minV?.toLocalTime()
                    val hiTime = maxV?.toLocalTime()
                    val (lo, hi) = sanitizeTimeBounds(loTime, hiTime)
                    val initTime = clampTime(initial.toLocalTime(), lo, hi)
                    val timeDialog = TimePickerDialog(
                        this,
                        android.R.style.Theme_Material_Dialog_Alert,
                        { _, hour, minute ->
                            val picked = clampTime(LocalTime.of(hour, minute), lo, hi)
                            var dt = LocalDateTime.of(date, picked)
                            if (minV != null && maxV != null && minV <= maxV) {
                                if (dt < minV) dt = minV
                                if (dt > maxV) dt = maxV
                            } else {
                                if (minV != null && dt < minV) dt = minV
                                if (maxV != null && dt > maxV) dt = maxV
                            }
                            val fmt = DateTimeFormatter.ofPattern(
                                if (showSeconds) "yyyy-MM-dd'T'HH:mm:ss" else "yyyy-MM-dd'T'HH:mm",
                                Locale.US,
                            )
                            answered = true
                            request.complete(prompt.confirm(dt.format(fmt)))
                        },
                        initTime.hour,
                        initTime.minute,
                        true,
                    )
                    timeDialog.setTitle(title)
                    timeDialog.setOnCancelListener { cancel() }
                    timeDialog.setOnDismissListener { cancel() }
                    timeDialog.show()
                },
                onCancel = cancel,
            )
            return
        }

        val initialDate = parsePromptDate(type, prompt.defaultValue) ?: LocalDate.now()
        val minDate = parsePromptDate(type, prompt.minValue)
        val maxDate = parsePromptDate(type, prompt.maxValue)
        showDatePickerDialog(
            title = title,
            initial = initialDate,
            min = minDate,
            max = maxDate,
            onPicked = { date ->
                val value = when (type) {
                    GeckoSession.PromptDelegate.DateTimePrompt.Type.MONTH -> YearMonth.from(date).toString()
                    GeckoSession.PromptDelegate.DateTimePrompt.Type.WEEK -> formatIsoWeek(date)
                    else -> date.toString()
                }
                answered = true
                request.complete(prompt.confirm(value))
            },
            onCancel = cancel,
        )
    }

    private fun showDatePickerDialog(
        title: String,
        initial: LocalDate,
        min: LocalDate?,
        max: LocalDate?,
        onPicked: (LocalDate) -> Unit,
        onCancel: () -> Unit,
    ) {
        val (lo, hi) = sanitizeDateBounds(min, max)
        val d = clampDate(initial, lo, hi)
        var picked = false
        val dialog = DatePickerDialog(
            this,
            android.R.style.Theme_Material_Dialog_Alert,
            { _, year, month, day ->
                picked = true
                onPicked(LocalDate.of(year, month + 1, day))
            },
            d.year,
            d.monthValue - 1,
            d.dayOfMonth,
        )
        dialog.setTitle(title)
        dialog.datePicker.apply {
            lo?.let { minDate = it.atStartOfDay(ZoneId.systemDefault()).toInstant().toEpochMilli() }
            hi?.let { maxDate = it.atStartOfDay(ZoneId.systemDefault()).toInstant().toEpochMilli() }
        }
        dialog.setOnCancelListener { if (!picked) onCancel() }
        dialog.setOnDismissListener { if (!picked) onCancel() }
        dialog.show()
    }

    private fun parsePromptDate(type: Int, value: String?): LocalDate? {
        if (value.isNullOrBlank()) return null
        return runCatching {
            when (type) {
                GeckoSession.PromptDelegate.DateTimePrompt.Type.MONTH -> YearMonth.parse(value).atDay(1)
                GeckoSession.PromptDelegate.DateTimePrompt.Type.WEEK -> LocalDate.parse(
                    "$value-1",
                    DateTimeFormatter.ofPattern("YYYY-'W'ww-e", Locale.UK),
                )
                else -> LocalDate.parse(value.substringBefore('T'))
            }
        }.getOrNull()
    }

    private fun parsePromptTime(value: String?): LocalTime? {
        if (value.isNullOrBlank()) return null
        return runCatching { LocalTime.parse(value.substringAfter('T', value)) }.getOrNull()
    }

    private fun parsePromptDateTime(value: String?): LocalDateTime? {
        if (value.isNullOrBlank()) return null
        return runCatching { LocalDateTime.parse(value) }.getOrNull()
    }

    private fun formatIsoWeek(date: LocalDate): String {
        val wf = WeekFields.ISO
        val year = date.get(wf.weekBasedYear())
        val week = date.get(wf.weekOfWeekBasedYear())
        return String.format(Locale.US, "%04d-W%02d", year, week)
    }

    private fun sanitizeDateBounds(min: LocalDate?, max: LocalDate?): Pair<LocalDate?, LocalDate?> =
        if (min != null && max != null && min > max) null to null else min to max

    private fun sanitizeTimeBounds(min: LocalTime?, max: LocalTime?): Pair<LocalTime?, LocalTime?> =
        if (min != null && max != null && min > max) null to null else min to max

    private fun clampDate(value: LocalDate, min: LocalDate?, max: LocalDate?): LocalDate {
        var v = value
        if (min != null && v < min) v = min
        if (max != null && v > max) v = max
        return v
    }

    private fun clampTime(value: LocalTime, min: LocalTime?, max: LocalTime?): LocalTime {
        var v = value
        if (min != null && v < min) v = min
        if (max != null && v > max) v = max
        return v
    }

    private fun showColorPrompt(prompt: GeckoSession.PromptDelegate.ColorPrompt, request: PromptRequest) {
        val initial = normalizeHex(prompt.defaultValue)
            ?: prompt.predefinedValues?.firstNotNullOfOrNull { normalizeHex(it) }
            ?: "#000000"
        enqueueCard({ request.cancel() }) { close ->
            presentCard(close) { card, _ ->
                card.addHeader(prompt.title.orEmpty().ifBlank { s(R.string.color_prompt_title) })
                val preview = View(this).apply {
                    background = GradientDrawable().apply {
                        setColor(Color.parseColor(initial))
                        cornerRadius = dp(8).toFloat()
                    }
                }
                card.addContent(preview, bottomMargin = 10, height = 48)
                val hex = card.addInput(
                    initial,
                    s(R.string.color_hex_hint),
                    InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS,
                )
                val error = TextView(this).apply {
                    text = s(R.string.color_invalid)
                    setTextColor(Color.rgb(255, 99, 99))
                    setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
                    visibility = View.GONE
                }
                card.addContent(error, bottomMargin = 4)

                fun updatePreview() {
                    val norm = normalizeHex(hex.text.toString())
                    if (norm != null) {
                        error.visibility = View.GONE
                        preview.background = GradientDrawable().apply {
                            setColor(Color.parseColor(norm))
                            cornerRadius = dp(8).toFloat()
                        }
                    }
                }
                hex.addTextChangedListener(object : TextWatcher {
                    override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
                    override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
                    override fun afterTextChanged(s: Editable?) = updatePreview()
                })

                val palette = prompt.predefinedValues
                    ?.mapNotNull { normalizeHex(it) }
                    ?.distinct()
                    .orEmpty()
                    .ifEmpty { DEFAULT_COLOR_PALETTE }
                val grid = GridLayout(this).apply {
                    columnCount = 5
                }
                for (color in palette) {
                    val swatch = View(this).apply {
                        background = GradientDrawable().apply {
                            setColor(Color.parseColor(color))
                            cornerRadius = dp(6).toFloat()
                        }
                        setOnClickListener {
                            hex.setText(color)
                            hex.setSelection(hex.text.length)
                            updatePreview()
                        }
                    }
                    val lp = GridLayout.LayoutParams(
                        GridLayout.spec(GridLayout.UNDEFINED, 1f),
                        GridLayout.spec(GridLayout.UNDEFINED, 1f),
                    ).apply {
                        width = 0
                        height = dp(40)
                        setMargins(dp(4), dp(4), dp(4), dp(4))
                    }
                    grid.addView(swatch, lp)
                }
                card.addContent(grid, bottomMargin = 6)
                card.addButtons(
                    BrowserPopupCard.Button(s(R.string.cancel)) { close(true) },
                    BrowserPopupCard.Button(s(R.string.ok), accent = true) {
                        val norm = normalizeHex(hex.text.toString())
                        if (norm == null) {
                            error.visibility = View.VISIBLE
                        } else {
                            request.complete(prompt.confirm(norm))
                            close(false)
                        }
                    },
                )
            }
        }
    }

    private fun normalizeHex(input: String?): String? {
        var text = input?.trim()?.removePrefix("#") ?: return null
        if (!Regex("^[0-9a-fA-F]{3}([0-9a-fA-F]{3})?$").matches(text)) return null
        if (text.length == 3) text = text.map { "$it$it" }.joinToString("")
        return "#" + text.lowercase(Locale.US)
    }

    // --- BrowserToolbar.Actions ---

    override fun onAddress(text: String) {
        if (text.isBlank()) return
        BrowserEngine.activeSession()?.loadUri(BrowserEngine.settings.urlFor(text))
    }

    override fun onReload() {
        BrowserEngine.activeSession()?.reload()
    }

    override fun onBack() {
        BrowserEngine.activeSession()?.goBack()
    }

    override fun onForward() {
        BrowserEngine.activeSession()?.goForward()
    }

    override fun onReader() = showReader()
    override fun onAvailability() = handleAvailabilityClick()

    override fun onBookmark() {
        val tab = BrowserEngine.activeTab() ?: return
        if (tab.url.isBlank() || tab.url == "about:blank") return
        val added = BrowserEngine.bookmarks.toggle(tab.title, tab.url)
        BrowserEngine.toast(s(if (added) R.string.bookmark_added else R.string.bookmark_removed))
        refresh()
    }

    override fun onMenu(anchor: View) {
        PopupMenu(this, anchor).apply {
            menu.add(s(R.string.menu_new_tab)).setOnMenuItemClickListener { BrowserEngine.newTab(null); true }
            menu.add(s(R.string.menu_bookmarks)).setOnMenuItemClickListener { showBookmarks(); true }
            menu.add(s(R.string.menu_downloads)).setOnMenuItemClickListener { showDownloads(); true }
            menu.add(s(R.string.menu_extensions)).setOnMenuItemClickListener { showExtensions(); true }
            show()
        }
    }

    override fun onTabs() {
        val list = listDialogBody()
        val dialog = AlertDialog.Builder(this)
            .setTitle(s(R.string.tabs_title, BrowserEngine.tabs.size))
            .setView(ScrollView(this).apply { addView(list) })
            .setPositiveButton(s(R.string.menu_new_tab)) { _, _ -> BrowserEngine.newTab(null) }
            .setNegativeButton(s(R.string.close), null)
            .create()
        BrowserEngine.tabs.forEachIndexed { i, tab ->
            list.addView(row(
                tab.title.ifBlank { s(R.string.menu_new_tab) }, tab.url, i == BrowserEngine.active,
                onOpen = { BrowserEngine.select(i); dialog.dismiss() },
                onClose = { BrowserEngine.close(i); dialog.dismiss(); onTabs() },
            ))
        }
        dialog.show()
    }

    private fun showBookmarks() {
        val list = listDialogBody()
        val items = BrowserEngine.bookmarks.list()
        val dialog = AlertDialog.Builder(this)
            .setTitle(s(R.string.menu_bookmarks))
            .setView(ScrollView(this).apply { addView(list) })
            .setNegativeButton(s(R.string.close), null)
            .create()
        if (items.isEmpty()) list.addView(note(s(R.string.bookmarks_empty)))
        items.forEach { b ->
            list.addView(row(
                b.title, b.url, false,
                onOpen = { BrowserEngine.activeSession()?.loadUri(b.url); dialog.dismiss() },
                onClose = { BrowserEngine.bookmarks.remove(b.url); dialog.dismiss(); showBookmarks(); refresh() },
            ))
        }
        dialog.show()
    }

    private fun showDownloads() {
        val list = listDialogBody()
        val items = DownloadManager.list()
        if (items.isEmpty()) list.addView(note(s(R.string.downloads_empty)))
        items.forEach { d ->
            val status = when (d.state) {
                DownloadManager.State.RUNNING ->
                    if (d.total > 0) s(R.string.download_progress, (d.done * 100 / d.total).toInt()) else s(R.string.download_progress_kb, (d.done / 1024).toInt())
                DownloadManager.State.DONE -> s(R.string.download_done)
                DownloadManager.State.FAILED -> s(R.string.download_failed)
            }
            list.addView(row(d.name, status, false, onOpen = null, onClose = null))
        }
        AlertDialog.Builder(this)
            .setTitle(s(R.string.menu_downloads))
            .setView(ScrollView(this).apply { addView(list) })
            .setNegativeButton(s(R.string.close), null)
            .show()
    }

    private fun showExtensions() {
        val controller = BrowserEngine.runtime().webExtensionController
        controller.list().accept { exts ->
            runOnUiThread {
                val list = listDialogBody()
                val builder = AlertDialog.Builder(this)
                    .setTitle(s(R.string.menu_extensions))
                    .setView(ScrollView(this).apply { addView(list) })
                    .setPositiveButton(s(R.string.ext_find)) { _, _ ->
                        BrowserEngine.newTab(s(R.string.amo_url))
                    }
                    .setNegativeButton(s(R.string.close), null)
                val dialog = builder.create()
                val user = exts.orEmpty().filter { !it.isBuiltIn }
                if (user.isEmpty()) list.addView(note(s(R.string.ext_empty)))
                user.forEach { e -> list.addView(extensionRow(controller, e) { dialog.dismiss(); showExtensions() }) }
                dialog.show()
            }
        }
    }

    private fun extensionRow(controller: WebExtensionController, e: WebExtension, reload: () -> Unit): View {
        val name = e.metaData.name ?: e.id
        val row = LinearLayout(this).apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(20), dp(10), dp(12), dp(10))
        }
        row.addView(text("$name ${e.metaData.version}", 16f, Color.WHITE), LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        row.addView(Switch(this).apply {
            isChecked = e.metaData.enabled
            setOnCheckedChangeListener { _, on ->
                val r = if (on) controller.enable(e, WebExtensionController.EnableSource.USER)
                else controller.disable(e, WebExtensionController.EnableSource.USER)
                r.accept({ runOnUiThread(reload) }, { runOnUiThread(reload) })
            }
        })
        row.addView(text("✕", 20f, Color.LTGRAY).apply {
            setPadding(dp(16), dp(4), dp(8), dp(4))
            setOnClickListener {
                AlertDialog.Builder(this@BrowserActivity)
                    .setTitle(s(R.string.ext_remove_title, name))
                    .setPositiveButton(s(R.string.remove)) { _, _ -> controller.uninstall(e).accept({ runOnUiThread(reload) }, { runOnUiThread(reload) }) }
                    .setNegativeButton(s(R.string.cancel), null)
                    .show()
            }
        })
        return row
    }

    // --- системная «Назад» и возврат в читалку ---

    @Deprecated("system Back")
    override fun onBackPressed() {
        if (popupCard != null) {
            dismissCurrentCard(true)
            return
        }
        val tab = BrowserEngine.activeTab()
        if (tab != null && tab.canGoBack) BrowserEngine.activeSession()?.goBack() else finish()
    }

    /** «MangaReader»: читалка — на передний план, браузер остаётся под ней. */
    private fun showReader() {
        startActivity(
            Intent().setClassName(this, "org.golang.app.GoNativeActivity")
                .addFlags(Intent.FLAG_ACTIVITY_REORDER_TO_FRONT),
        )
    }

    // --- элементы диалогов ---

    private fun listDialogBody() = LinearLayout(this).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(0, dp(8), 0, dp(8))
    }

    private fun row(title: String, subtitle: String, current: Boolean, onOpen: (() -> Unit)?, onClose: (() -> Unit)?): View {
        val row = LinearLayout(this).apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(20), dp(10), dp(12), dp(10))
            if (current) setBackgroundColor(Color.argb(60, 143, 143, 255))
        }
        val texts = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(text(title, 16f, Color.WHITE).apply { maxLines = 2 })
            if (subtitle.isNotBlank()) addView(text(subtitle, 13f, Color.LTGRAY).apply { maxLines = 1 })
            if (onOpen != null) setOnClickListener { onOpen() }
        }
        row.addView(texts, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        if (onClose != null) {
            row.addView(text("✕", 20f, Color.LTGRAY).apply {
                setPadding(dp(16), dp(4), dp(8), dp(4))
                setOnClickListener { onClose() }
            })
        }
        return row
    }

    private fun note(s: String) = text(s, 15f, Color.LTGRAY).apply { setPadding(dp(20), dp(12), dp(20), dp(12)) }

    private fun text(s: String, sp: Float, color: Int) = TextView(this).apply {
        text = s
        setTextColor(color)
        setTextSize(TypedValue.COMPLEX_UNIT_SP, sp)
    }

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    companion object {
        private const val TAG = "MangaBrowser"
        private const val REQUEST_FILE = 4107
        private const val REQUEST_CAPTURE = 4108
        private val DEFAULT_COLOR_PALETTE = listOf(
            "#000000", "#434343", "#666666", "#999999", "#b7b7b7", "#cccccc", "#efefef", "#ffffff",
            "#980000", "#ff0000", "#ff9900", "#ffff00", "#00ff00", "#00ffff", "#4a86e8", "#0000ff",
            "#9900ff", "#ff00ff", "#e6b8af", "#f4cccc", "#fce5cd", "#fff2cc", "#d9ead3", "#d0e0e3",
            "#c9daf8", "#cfe2f3", "#d9d2e9", "#ead1dc", "#7f6000", "#38761d", "#0b5394", "#674ea7",
        )
    }
}
