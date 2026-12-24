// Package ui содержит оболочку приложения: окно, навигацию и уведомления.
package ui

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/driver/mobile"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/app"
	"mangareader/internal/display"
	"mangareader/internal/i18n"
	"mangareader/internal/mobilebrowser"
	"mangareader/internal/model"
	"mangareader/internal/ui/details"
	"mangareader/internal/ui/reader"
	"mangareader/internal/ui/screens"
)

// Shell — главное окно: вкладки экранов и слой уведомлений поверх них.
type Shell struct {
	svc    *app.Services
	Window fyne.Window
	Tabs   *container.AppTabs
	Toast  *Toast

	Reader  *reader.Reader
	Details *details.Details

	// actions — действия меню галереи (карточки и страница произведения)
	actions *screens.GalleryActions
	// do выполняет функцию в UI-потоке (fyne.Do); подменяется в тестах.
	do func(func())
	// progress — отложенное сохранение позиции чтения
	progress progressState
	// confirm показывает диалог подтверждения; подменяется в тестах.
	confirm func(title, text, confirm string, cb func(bool))
	// choose показывает диалог выбора варианта (индекс в options, -1 —
	// отмена); подменяется в тестах.
	choose func(title, text string, options []string, cb func(int))
	// shareOriginal, shareTemp, shareText подменяются в тестах; nil —
	// сервисы передачи архива и пакет internal/share.
	shareOriginal func(model.Key) error
	shareTemp     func(model.Key) error
	shareText     func(subject, text string) error
	// needsWriteAccess — к папке библиотеки доступ только на чтение (Android);
	// подменяется в тестах.
	needsWriteAccess func() bool

	libraryTab  *container.TabItem
	searchTab   *container.TabItem
	statsTab    *container.TabItem
	errorsTab   *container.TabItem // есть в Tabs, только пока есть ошибки
	settingsTab *container.TabItem
	watching    bool     // наблюдение за папкой запущено
	onStopped   []func() // действия при выходе

	library *screens.Library
	search  *screens.Search
	stats   *screens.Stats
	errors  *screens.Errors
	// grid — размер карточек, общий для библиотеки и поиска
	grid     *screens.GridMetrics
	settings *screens.Settings
	// mobile — платформа Android (порядок вкладок и положение возврата
	// «Статистики»); запоминается при сборке окна.
	mobile bool
	// libRev — номер изменения библиотеки: растёт после сканирования с
	// изменённым списком галерей, удаления из приложения и правки своих или
	// скрытых тегов. Поиск повторяет запрос только при новом номере.
	libRev int
}

// libraryChanged отмечает изменение библиотеки помимо сканирования; если
// открыта вкладка «Поиск» или «Статистика», она обновляется сразу.
func (s *Shell) libraryChanged() {
	s.libRev++
	s.refreshOpenTab()
}

// refreshOpenTab обновляет открытую вкладку, зависящую от состава
// библиотеки: поиск повторяет запрос, статистика пересчитывается (только
// если библиотека изменилась с прошлого раза).
func (s *Shell) refreshOpenTab() {
	switch s.Tabs.Selected() {
	case s.searchTab:
		s.search.Rerun()
	case s.statsTab:
		s.stats.Rerun()
	}
}

// NewShell создаёт окно и все экраны. Экраны создаются один раз и
// сохраняют состояние при переключении вкладок.
func NewShell(a fyne.App, svc *app.Services) *Shell {
	s := &Shell{Window: a.NewWindow("MangaReader"), do: fyne.Do}
	s.confirm = func(title, text, confirm string, cb func(bool)) {
		screens.Confirm(title, text, confirm, cb, s.Window)
	}
	s.choose = func(title, text string, options []string, cb func(int)) {
		showChoice(title, text, options, cb, s.Window)
	}
	s.needsWriteAccess = svc.NeedsWriteAccess
	mobile := isMobile()
	s.mobile = mobile

	var bottomInset float32
	if mobile {
		bottomInset = theme.IconInlineSize() * 3 // высота нижних вкладок
	}
	s.Toast = NewToast(bottomInset)

	s.svc = svc
	var choose func()
	if svc.CanChooseFolder {
		choose = s.ChooseFolder
	}
	s.Reader = reader.New(a, s.Window, svc.Library, svc.Settings, s.Toast.Show)
	s.Details = details.New(s.Window, svc.Library, svc.Thumbs, s.Reader.Open, s.SearchFor)
	// «Домой»: закрыть слои, остаётся вкладка, с которой пользователь пришёл
	s.Reader.SetOnHome(func() {
		s.Reader.Close()
		s.Details.Close()
	})
	s.actions = s.newActions()
	s.Details.SetMenu(s.actions.DetailsMenu)
	s.Details.SetTagEditor(shellTags{s}, s.Toast.Show)
	s.grid = screens.NewGridMetrics(svc.Settings)
	s.library = screens.NewLibrary(svc, s.grid, s.Toast.Show, s.actions, choose)
	s.search = screens.NewSearch(svc, s.grid, s.actions)
	s.errors = screens.NewErrors(svc.Problems)
	s.stats = screens.NewStats(svc, s.Window, s.SearchFor, s.actions.Open)
	s.search.SetRevision(func() int { return s.libRev })
	s.stats.SetRevision(func() int { return s.libRev })
	// поиск, статистика и ошибки отражают содержимое папки после каждого сканирования
	s.library.OnScanned = func(changed bool) {
		if changed {
			s.libRev++
		}
		s.search.Rerun()
		if s.Tabs.Selected() == s.statsTab {
			s.stats.Rerun()
		}
		s.updateErrors()
		s.svc.PruneLinks()
		s.svc.PruneCovers()
	}
	s.settings = screens.NewSettings(a, s.Window, svc, s.Toast.Show, choose, s.search.SetMode, func(mode string) {
		s.library.SetRandomMode(mode)
		s.search.SetRandomMode(mode)
	}, s.grid.Reload, s.onStatsToggle) // плотность сетки — сразу в библиотеке и поиске
	s.settings.OnSortChanged = func() {
		s.library.StartSortChanged()
		s.search.StartSortChanged()
	}
	s.settings.OnTabSuggest = s.search.SetTabSuggest
	s.setupBrowser(a)

	s.libraryTab = container.NewTabItemWithIcon(i18n.T("tab.library"), theme.StorageIcon(), tabContent(s.library.Content()))
	s.searchTab = container.NewTabItemWithIcon(i18n.T("tab.search"), theme.SearchIcon(), tabContent(s.search.Content()))
	s.statsTab = container.NewTabItemWithIcon(i18n.T("tab.stats"), theme.ListIcon(), tabContent(s.stats.Content()))
	s.errorsTab = container.NewTabItemWithIcon(i18n.T("tab.errors"), errorIcon(), tabContent(s.errors.Content()))
	s.errorsTab.SetImportance(widget.DangerImportance)
	s.settingsTab = container.NewTabItemWithIcon(i18n.T("tab.settings"), theme.SettingsIcon(), tabContent(s.settings.Content()))
	// «Ошибки» добавляется между «Статистикой»/«Поиском» и «Настройками»,
	// когда появляются ошибки (updateErrors). «Статистика» есть, только пока
	// раздел включён в настройках.
	statsOn := app.StatsEnabled(svc.Settings)
	if mobile {
		if statsOn {
			s.Tabs = container.NewAppTabs(s.libraryTab, s.searchTab, s.statsTab, s.settingsTab)
		} else {
			s.Tabs = container.NewAppTabs(s.libraryTab, s.searchTab, s.settingsTab)
		}
	} else {
		if statsOn {
			s.Tabs = container.NewAppTabs(s.statsTab, s.libraryTab, s.searchTab, s.settingsTab)
		} else {
			s.Tabs = container.NewAppTabs(s.libraryTab, s.searchTab, s.settingsTab)
		}
	}
	// «Библиотека» на ПК больше не первая: стартовая вкладка — явно
	s.Tabs.Select(s.libraryTab)
	s.Tabs.OnSelected = func(item *container.TabItem) {
		switch item {
		case s.searchTab:
			s.search.Rerun()
		case s.statsTab:
			s.stats.Rerun()
		case s.errorsTab:
			s.updateErrors()
		case s.settingsTab:
			s.settings.UpdateCoverCache()
		}
	}
	if mobile {
		s.Tabs.SetTabLocation(container.TabLocationBottom)
	} else {
		s.Tabs.SetTabLocation(container.TabLocationLeading)
	}

	// Слои поверх вкладок: страница произведения, над ней читалка, сверху
	// уведомления. Вкладки под слоями сохраняют состояние.
	s.Window.SetContent(container.NewStack(s.Tabs, s.Details.Layer(), s.Reader.Layer(), s.Toast.Layer()))
	s.Details.SetOnVisibility(s.updateLayers)
	s.Reader.SetOnVisibility(s.updateLayers)
	s.Window.Canvas().SetOnTypedKey(s.typedKey)
	// масштаб страницы: Ctrl+«=», Ctrl+«+», Ctrl+«−», Ctrl+0 — в читалке, если
	// фокус не в поле ввода номера страницы
	for _, sc := range s.Reader.ZoomShortcuts() {
		s.Window.Canvas().AddShortcut(sc, s.zoomShortcut)
	}
	// нажатия (без автоповтора) — чтобы читалка ограничивала только автоповтор
	if dc, ok := s.Window.Canvas().(desktop.Canvas); ok {
		dc.SetOnKeyDown(func(ev *fyne.KeyEvent) {
			if s.Reader.Visible() {
				s.Reader.KeyDown(ev.Name)
			}
		})
	}
	s.Window.Resize(fyne.NewSize(960, 640))

	// Сканирование при запуске и при возврате на передний план
	// (например, после копирования архивов по USB на Android).
	a.Lifecycle().SetOnStarted(func() {
		fyne.Do(func() {
			// Android, первый запуск: папка ещё не выбрана — сразу системный выбор
			if svc.CanChooseFolder && !svc.FolderChosen() {
				s.ChooseFolder()
			}
			// библиотека из каталога — сразу, до окончания сканирования
			s.library.ShowCached(svc.Cached)
			s.updateErrors()
			s.library.AutoRefresh()
			s.attachBrowser()
			s.applyDisplay()
			s.startProbe()
		})
		s.startWatcher(a)
	})
	s.setupProgress(a) // до svc.Close: последняя позиция попадает в базу
	s.addOnStopped(svc.Close)
	a.Lifecycle().SetOnEnteredForeground(func() {
		fyne.Do(func() {
			s.library.AutoRefresh()
			s.applyDisplay() // повтор безвреден: после браузера окно снова наше
		})
	})

	if svc.LibraryErr != nil {
		s.Toast.ShowFor(i18n.T("shell.library_prepare_failed", "Error", screens.ErrorText(svc.LibraryErr)), DefaultToastDuration*2)
	}
	if svc.UserDataBackup != "" {
		s.Toast.ShowFor(i18n.T("shell.userdata_recovered", "File", filepath.Base(svc.UserDataBackup)), DefaultToastDuration*3)
	}
	return s
}

// setupBrowser подключает встроенный браузер (Windows): кнопка «Браузер»
// в библиотеке, «Открыть в браузере» на странице произведения, закрытие
// браузера при выходе. Без встроенного браузера ссылка открывается в
// системном браузере.
func (s *Shell) setupBrowser(a fyne.App) {
	if s.svc.MobileBrowser {
		s.setupMobileBrowser()
		return
	}
	b := s.svc.Browser
	if b == nil {
		s.setOpenURL(func(u string) {
			if pu, err := url.Parse(u); err == nil {
				if err := a.OpenURL(pu); err != nil {
					s.Toast.Show(i18n.T("shell.open_link_failed", "Error", screens.ErrorText(err)))
				}
			}
		})
		return
	}
	// Open может ждать готовности браузера — не в UI-потоке
	open := func(u string) {
		go func() {
			if err := b.Open(u); err != nil {
				s.Toast.Show(screens.ErrorText(err))
			}
		}()
	}
	s.library.AddTool(widget.NewButtonWithIcon(i18n.T("library.browser"), theme.ComputerIcon(), func() { open("") }))
	s.setOpenURL(open)
	// браузер сообщил адрес страницы скачанного файла: разобрать файл заново
	// (Invalidate ждёт идущего сканирования — вызывается в горутине моста)
	b.SetHandlers(func(rel string) {
		s.svc.Library.Invalidate(rel)
		fyne.Do(s.library.RequestScan)
	}, nil)
	b.SetOnState(func(running bool) { fyne.Do(func() { s.settings.SetBrowserRunning(running) }) })
	// обозначение наличия произведений библиотеки в расширении Firefox
	b.SetAvailability(s.svc.Availability)
	b.SetOpenWorkHandler(func(key string) {
		if err := s.OpenWorkByKey(key); err != nil {
			log.Printf("browser: availability open: %v", err)
		}
	})
	s.addOnStopped(b.Close)
}

// setupMobileBrowser подключает встроенный браузер Android: кнопка
// «Браузер» в библиотеке, «Открыть в браузере» — в новой вкладке, загрузки
// браузера — адрес страницы и повторный разбор файла.
func (s *Shell) setupMobileBrowser() {
	open := func(u string) {
		if s.needsWriteAccess() {
			// папка выбрана до появления браузера — доступ только на чтение
			s.askWriteAccess()
			return
		}
		if err := s.svc.OpenMobileBrowser(u); err != nil {
			s.Toast.Show(i18n.T("shell.browser_open_failed", "Error", screens.ErrorText(err)))
		}
	}
	s.library.AddTool(widget.NewButtonWithIcon(i18n.T("library.browser"), theme.ComputerIcon(), func() { open("") }))
	s.setOpenURL(open)
	mobilebrowser.SetDownloadHandler(func(rel, page string) {
		// поток загрузки Android: Invalidate ждёт идущего сканирования
		s.svc.OnDownloaded(rel, page)
		fyne.Do(s.library.RequestScan)
	})
	// обозначение наличия: content script Android (через JNI) и нативный
	// тулбар/плашка обращаются к индексу и открывают карточку через Shell
	mobilebrowser.SetAvailability(s.svc.Availability, s.OpenWorkByKey)
}

// attachBrowser передаёт браузеру главное окно, к которому привязываются его
// окна. Вызывать из UI-потока после показа окна.
func (s *Shell) attachBrowser() {
	b := s.svc.Browser
	nw, ok := s.Window.(driver.NativeWindow)
	if b == nil || !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		if wc, ok := ctx.(driver.WindowsWindowContext); ok {
			b.SetOwner(wc.HWND)
		}
	})
}

// addOnStopped добавляет действие при выходе из приложения.
func (s *Shell) addOnStopped(f func()) {
	s.onStopped = append(s.onStopped, f)
	fyne.CurrentApp().Lifecycle().SetOnStopped(func() {
		for _, f := range s.onStopped {
			f()
		}
	})
}

// startWatcher запускает наблюдение за папкой библиотеки (ПК): изменения
// в папке пересканируют библиотеку. Останавливается при выходе.
func (s *Shell) startWatcher(a fyne.App) {
	w := s.svc.Watcher
	if w == nil || s.watching {
		return
	}
	s.watching = true
	ctx, cancel := context.WithCancel(context.Background())
	s.addOnStopped(cancel)
	go w.Run(ctx, func() { fyne.Do(s.library.RequestScan) })
}

// ChooseFolder открывает системный выбор папки библиотеки (Android). После
// выбора разрешение делается постоянным, библиотека пересканируется.
// Отмена оставляет прежнюю папку (или экран «Выберите папку»).
func (s *Shell) ChooseFolder() {
	dialog.ShowFolderOpen(func(lu fyne.ListableURI, err error) {
		if err != nil {
			s.Toast.Show(i18n.T("shell.choose_folder_failed", "Error", screens.ErrorText(err)))
			return
		}
		if lu == nil {
			s.library.Refresh() // покажет «Выберите папку», если папки нет
			return
		}
		if err := s.svc.SetFolder(lu.String()); err != nil {
			s.Toast.Show(i18n.T("shell.set_folder_failed", "Error", screens.ErrorText(err)))
			return
		}
		s.settings.Update()
		s.library.Refresh()
	}, s.Window)
}

// errorIcon — иконка вкладки «Ошибки»: цвета ошибки темы.
func errorIcon() fyne.Resource { return theme.NewErrorThemedResource(theme.ErrorIcon()) }

// errorsTabShown сообщает, есть ли вкладка «Ошибки» в панели вкладок.
func (s *Shell) errorsTabShown() bool {
	for _, it := range s.Tabs.Items {
		if it == s.errorsTab {
			return true
		}
	}
	return false
}

// updateErrors обновляет экран ошибок, вкладку «Ошибки» и число на ней.
// Вкладка есть, только пока есть ошибки; красная иконка и подпись — всегда,
// пока она есть. Открытая вкладка «Ошибки» означает, что пользователь видит
// все записи, — они отмечаются просмотренными (в том числе появившиеся, пока
// вкладка открыта).
func (s *Shell) updateErrors() {
	p := s.svc.Problems
	has := len(p.Items()) > 0
	if has && s.Tabs.Selected() == s.errorsTab {
		p.MarkAllSeen()
	}
	s.errors.Refresh()
	switch shown := s.errorsTabShown(); {
	case has && !shown:
		s.showErrorsTab()
	case !has && shown:
		s.hideErrorsTab()
	}
	if !has {
		return
	}
	icon := errorIcon()
	if n := p.Unseen(); n > 0 {
		settings := fyne.CurrentApp().Settings()
		th, v := settings.Theme(), settings.ThemeVariant()
		errColor := th.Color(theme.ColorNameError, v)
		// иконка и кружок одного цвета — кольцо цвета фона их разделяет
		icon = BadgeIcon(theme.ErrorIcon(), n, errColor, errColor, th.Color(theme.ColorNameBackground, v))
	}
	if s.errorsTab.Icon != icon {
		s.errorsTab.Icon = icon
		s.Tabs.Refresh()
	}
}

// showErrorsTab вставляет вкладку «Ошибки» перед «Настройками». Выбранной
// остаётся прежняя вкладка: Fyne хранит выбор по номеру, вставка сдвинула бы
// «Настройки» под выбор «Ошибок».
func (s *Shell) showErrorsTab() {
	prev := s.Tabs.Selected()
	items := make([]*container.TabItem, 0, len(s.Tabs.Items)+1)
	for _, it := range s.Tabs.Items {
		if it == s.settingsTab {
			items = append(items, s.errorsTab)
		}
		items = append(items, it)
	}
	s.Tabs.SetItems(items)
	if prev != nil && s.Tabs.Selected() != prev {
		s.Tabs.Select(prev)
	}
}

// hideErrorsTab убирает вкладку «Ошибки»; если она выбрана, сначала
// выбирается «Библиотека» (безусловно).
func (s *Shell) hideErrorsTab() {
	if s.Tabs.Selected() == s.errorsTab {
		s.Tabs.Select(s.libraryTab)
	}
	s.Tabs.Remove(s.errorsTab)
	s.errorsTab.Icon = errorIcon() // без числа, если вкладка вернётся
}

// statsTabShown сообщает, есть ли вкладка «Статистика» в панели вкладок.
func (s *Shell) statsTabShown() bool {
	for _, it := range s.Tabs.Items {
		if it == s.statsTab {
			return true
		}
	}
	return false
}

// showStatsTab возвращает вкладку «Статистика» на платформенное место:
// на Windows — первой, на Android — после «Поиска». Выбранной остаётся
// прежняя вкладка: Fyne хранит выбор по номеру, вставка сдвинула бы его.
func (s *Shell) showStatsTab() {
	if s.statsTabShown() {
		return
	}
	prev := s.Tabs.Selected()
	items := make([]*container.TabItem, 0, len(s.Tabs.Items)+1)
	if !s.mobile {
		items = append(items, s.statsTab)
	}
	for _, it := range s.Tabs.Items {
		items = append(items, it)
		if s.mobile && it == s.searchTab {
			items = append(items, s.statsTab)
		}
	}
	s.Tabs.SetItems(items)
	if prev != nil && s.Tabs.Selected() != prev {
		s.Tabs.Select(prev)
	}
}

// hideStatsTab убирает вкладку «Статистика»; если она выбрана, выбирается
// «Библиотека», иначе сохраняется прежняя выбранная вкладка (Fyne после
// Remove сдвигает номер выбора). Экран статистики не уничтожается и
// сохраняет состояние для повторного включения.
func (s *Shell) hideStatsTab() {
	prev := s.Tabs.Selected()
	if s.statsTabShown() {
		s.Tabs.Remove(s.statsTab)
	}
	target := prev
	if target == nil || target == s.statsTab {
		target = s.libraryTab
	}
	if s.Tabs.Selected() != target {
		s.Tabs.Select(target)
	}
}

// onStatsToggle сохраняет настройку показа раздела «Статистика», показывает
// или скрывает вкладку и при выключении отменяет идущий подсчёт.
func (s *Shell) onStatsToggle(on bool) {
	app.SetStatsEnabled(s.svc.Settings, on)
	if on {
		s.showStatsTab()
		return
	}
	s.hideStatsTab()
	s.stats.Cancel()
}

// Errors — экран ошибок и его вкладка (для тестов); вкладка есть в Tabs,
// только пока есть ошибки.
func (s *Shell) Errors() (*screens.Errors, *container.TabItem) { return s.errors, s.errorsTab }

// Stats — экран статистики (для тестов).
func (s *Shell) Stats() *screens.Stats { return s.stats }

// TabTitles — подписи вкладок по порядку (для тестов).
func (s *Shell) TabTitles() []string {
	out := make([]string, len(s.Tabs.Items))
	for i, it := range s.Tabs.Items {
		out[i] = it.Text
	}
	return out
}

// updateLayers скрывает слои, полностью закрытые слоем выше: вкладки — под
// страницей произведения и читалкой, страницу произведения — под читалкой.
// Скрытый слой не получает ввод (нажатия не проходят сквозь фон верхнего
// слоя) и не рисуется; вкладки сохраняют выбранную вкладку, прокрутку и
// текст поиска. Вызывается после открытия и закрытия слоёв.
func (s *Shell) updateLayers() {
	layer := s.Details.Layer()
	switch {
	case s.Reader.Visible():
		s.hideLayer(s.Tabs)
		s.hideLayer(layer)
	case s.Details.Visible():
		s.hideLayer(s.Tabs)
		s.showLayer(layer)
	default:
		s.showLayer(s.Tabs)
	}
}

func (s *Shell) hideLayer(o fyne.CanvasObject) {
	if o.Visible() {
		o.Hide()
	}
}

// showLayer показывает слой. Container.Show не перерисовывает, а Refresh
// контейнера освободил бы текстуры изображений — только canvas.Refresh.
func (s *Shell) showLayer(o fyne.CanvasObject) {
	if o.Visible() {
		return
	}
	o.Show()
	s.Window.Canvas().Refresh(o)
}

// SearchFor открывает вкладку «Поиск» с запросом text: закрывает слои
// (страницу произведения, читалку) и сразу выполняет поиск.
func (s *Shell) SearchFor(text string) {
	s.Reader.Close()
	s.Details.Close()
	s.Tabs.Select(s.searchTab)
	s.search.SetQuery(text)
}

// ShowApp выводит главное окно приложения на передний план (Windows — через
// владельца окон браузера; Android активность выводит Kotlin-мост). Вызывать
// из UI-потока.
func (s *Shell) ShowApp() {
	if s.svc.Browser != nil {
		s.svc.Browser.BringToFront()
	}
	if s.Window != nil {
		s.Window.RequestFocus()
	}
}

// OpenWorkByKey открывает карточку произведения по ключу из фонового потока
// (мост расширения Firefox, JNI Android): ключ проверяется по текущему
// индексу наличия и списку библиотеки, карточка открывается в UI-потоке
// через fyne.Do, главное окно выводится на передний план. Неизвестный ключ
// отклоняется без открытия карточки.
func (s *Shell) OpenWorkByKey(key string) error {
	if s.svc.Availability == nil {
		return fmt.Errorf("availability service is unavailable")
	}
	entry, ok := s.svc.Availability.OpenTarget(key)
	if !ok {
		return fmt.Errorf("work %q is not in the library", key)
	}
	k, err := model.ParseKey(entry.Key)
	if err != nil {
		return fmt.Errorf("work %q: %w", key, err)
	}
	g, ok := s.svc.Library.Get(k)
	if !ok {
		return fmt.Errorf("work %q is not in the library", entry.Key)
	}
	do := s.do
	if do == nil {
		do = fyne.Do
	}
	do(func() {
		s.Reader.Close()
		s.Details.Open(g)
		s.ShowApp()
	})
	return nil
}

// HandleAvailabilityClick выполняет действие клика по обозначению наличия:
// при настройке «Переключиться в приложение» просто выводит приложение на
// передний план без карточки, иначе открывает карточку произведения key.
func (s *Shell) HandleAvailabilityClick(key string) error {
	if app.BrowserAvailabilityClick(s.svc.Settings) == app.AvailabilityClickApp {
		do := s.do
		if do == nil {
			do = fyne.Do
		}
		do(s.ShowApp)
		return nil
	}
	return s.OpenWorkByKey(key)
}

// tabContent — содержимое вкладки в простом контейнере. Вкладки показывают
// и скрывают своё содержимое при каждом выборе, а Show виджета (прокрутки,
// сетки) обновляет всё его дерево: на телефоне это десятки миллисекунд.
// Show контейнера только снимает флаг Hidden.
func tabContent(obj fyne.CanvasObject) fyne.CanvasObject { return container.NewStack(obj) }

// applyDisplay применяет настройку частоты экрана (Android). Вызывать из
// UI-потока.
func (s *Shell) applyDisplay() {
	if !display.Supported {
		return
	}
	if err := display.SetMax60(app.DisplayMax60(s.svc.Settings)); err != nil {
		log.Printf("display refresh rate: %v", err)
	}
}

// zoomShortcut — сочетание масштаба: только в открытой читалке без фокуса.
func (s *Shell) zoomShortcut(sc fyne.Shortcut) {
	if s.Reader.Visible() && s.Window.Canvas().Focused() == nil {
		s.Reader.ZoomShortcut(sc)
	}
}

// Library — экран библиотеки (для тестов).
func (s *Shell) Library() *screens.Library { return s.library }

// Search — экран поиска (для тестов).
func (s *Shell) Search() *screens.Search { return s.search }

// Settings — экран настроек (для тестов).
func (s *Shell) Settings() *screens.Settings { return s.settings }

// typedKey — клавиши без фокуса. Esc и «Назад» закрывают верхний слой:
// читалку, затем страницу произведения; прочие клавиши уходят в читалку.
// Когда слоёв нет, «Назад» сворачивает приложение: раз обработчик задан,
// Fyne сам этого не делает.
func (s *Shell) typedKey(ev *fyne.KeyEvent) {
	back := ev.Name == fyne.KeyEscape || ev.Name == mobile.KeyBack
	switch {
	case s.Reader.Visible():
		if back {
			s.Reader.Close()
			return
		}
		s.Reader.TypedKey(ev.Name)
	case s.Details.Visible():
		if back {
			s.Details.Close()
		}
	case ev.Name == mobile.KeyBack:
		if d, ok := fyne.CurrentApp().Driver().(interface{ GoBack() }); ok {
			d.GoBack()
		}
	}
}

// isMobile — приложение на телефоне (порядок вкладок, нижняя панель);
// подменяется в тестах.
var isMobile = func() bool { return fyne.CurrentDevice().IsMobile() }
