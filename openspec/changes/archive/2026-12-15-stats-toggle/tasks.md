## 1. Настройка и сервис

- [x] 1.1 `internal/app/stats.go`: ключ `stats.enabled` + `StatsEnabled(s) bool` (по умолчанию true) и `SetStatsEnabled(s, on)` рядом с остальными `stats.*`
- [x] 1.2 `internal/app/stats.go`: метод `StatsService.Cancel()` — отмена летящего подсчёта под мьютексом, без паники при отсутствии запросов
- [x] 1.3 Тесты `internal/app`: чтение по умолчанию (нет ключа → true), запись/чтение, `Cancel()` останавливает `Request` (done не вызывается или вызов не доставляется)

## 2. Экран настроек

- [x] 2.1 `internal/i18n/locales/*.json`: ключи карточки «Статистика» и галочки «Показывать раздел» (ru/en)
- [x] 2.2 `internal/ui/screens/settings.go`: карточка «Статистика» с галочкой, колбэк `onStatsToggle func(bool)` в `NewSettings`; начальное состояние — из `app.StatsEnabled`
- [x] 2.3 Тест настроек: галочка читает настройку при создании, колбэк получает новое состояние

## 3. Оболочка

- [x] 3.1 `internal/ui/shell.go`: `NewShell` читает `app.StatsEnabled` и не включает `statsTab` в `Tabs` при выключенном разделе (порядок остальных вкладок не меняется)
- [x] 3.2 `internal/ui/shell.go`: `showStatsTab()`/`hideStatsTab()` по образцу вкладки «Ошибки» — возврат на платформенное место (Windows — первой, Android — после «Поиска»), при скрытии выбранной вкладки выбирается «Библиотека», выбор после пересборки восстанавливается явно
- [x] 3.3 `internal/ui/shell.go`: `onStatsToggle` сохраняет настройку (`app.SetStatsEnabled`), вызывает show/hide и `StatsService.Cancel()` при выключении
- [x] 3.4 `internal/ui/shell.go`: `hideErrorsTab()` выбирает «Библиотеку» вместо «Статистики» (безусловно)
- [x] 3.5 Тесты `internal/ui`: порядок вкладок при выключенном разделе на Windows и Android; выкл./вкл. в сеансе возвращает вкладку на место и сохраняет выбор; выкл. при выбранной «Статистике» выбирает «Библиотеку»; скрытие «Ошибок» выбирает «Библиотеку» (поправить `stats_tabs_test.go:97`)

## 4. Документация

- [x] 4.1 `docs/ru/user-guide.md` и `docs/en/user-guide.md`: раздел «Статистика» — как выключить и что при этом происходит; настройки — новая галочка
- [x] 4.2 `docs/ru/architecture.md` и `docs/en/architecture.md`: `stats.enabled` в списке настроек статистики; динамичность вкладки «Статистика» и fallback «Ошибок» на «Библиотеку»

## 5. Проверка

- [x] 5.1 `make test` (go vet + go test) — без гонок и падений
- [x] 5.2 `make build-windows` и `make build-android` — обе платформы собираются
