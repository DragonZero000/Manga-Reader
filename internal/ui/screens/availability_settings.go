package screens

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/app"
	"mangareader/internal/i18n"
	"mangareader/internal/storage"
)

// availabilityControls — виджеты блока «Обозначение наличия» в карточке
// настроек браузера (Windows и Android).
type availabilityControls struct {
	show        *widget.Check
	currentPage *widget.Check
	titleMatch  *widget.Check
	style       *widget.Select
	click       *widget.Select
	blacklist   *widget.Entry

	styleByLabel map[string]string
	clickByLabel map[string]string
}

// newAvailabilitySection собирает блок «Обозначение наличия». Изменения
// сохраняются сразу и применяются к открытому браузеру без перезапуска.
func newAvailabilitySection(st storage.Settings) (*fyne.Container, *availabilityControls) {
	c := &availabilityControls{
		styleByLabel: map[string]string{},
		clickByLabel: map[string]string{},
	}

	c.show = widget.NewCheck("", func(on bool) {
		app.SetBrowserAvailabilityShow(st, on)
	})
	c.show.SetChecked(app.BrowserAvailabilityShow(st))
	showRow := wrappedCheckRow(i18n.T("browser.availability.show"), c.show)

	styleLabels := []string{
		i18n.T("browser.availability.style.icon_text"),
		i18n.T("browser.availability.style.icon"),
	}
	c.styleByLabel[styleLabels[0]] = app.AvailabilityStyleIconText
	c.styleByLabel[styleLabels[1]] = app.AvailabilityStyleIcon
	c.style = widget.NewSelect(styleLabels, func(label string) {
		if v, ok := c.styleByLabel[label]; ok {
			app.SetBrowserAvailabilityStyle(st, v)
		}
	})
	c.style.SetSelected(i18n.T("browser.availability.style." + app.BrowserAvailabilityStyle(st)))

	c.currentPage = widget.NewCheck("", func(on bool) {
		app.SetBrowserAvailabilityCurrentPage(st, on)
	})
	c.currentPage.SetChecked(app.BrowserAvailabilityCurrentPage(st))
	currentRow := wrappedCheckRow(i18n.T("browser.availability.current_page"), c.currentPage)

	c.titleMatch = widget.NewCheck("", func(on bool) {
		app.SetBrowserAvailabilityTitleMatch(st, on)
	})
	c.titleMatch.SetChecked(app.BrowserAvailabilityTitleMatch(st))
	titleRow := wrappedCheckRow(i18n.T("browser.availability.title_match"), c.titleMatch)

	clickLabels := []string{
		i18n.T("browser.availability.click.card"),
		i18n.T("browser.availability.click.app"),
	}
	c.clickByLabel[clickLabels[0]] = app.AvailabilityClickCard
	c.clickByLabel[clickLabels[1]] = app.AvailabilityClickApp
	c.click = widget.NewSelect(clickLabels, func(label string) {
		if v, ok := c.clickByLabel[label]; ok {
			app.SetBrowserAvailabilityClick(st, v)
		}
	})
	c.click.SetSelected(i18n.T("browser.availability.click." + app.BrowserAvailabilityClick(st)))

	c.blacklist = widget.NewMultiLineEntry()
	c.blacklist.Wrapping = fyne.TextWrapWord
	c.blacklist.SetPlaceHolder(i18n.T("browser.availability.blacklist_placeholder"))
	c.blacklist.SetText(app.BrowserAvailabilityBlacklist(st))
	c.blacklist.OnChanged = func(text string) {
		app.SetBrowserAvailabilityBlacklist(st, text)
	}

	form := container.NewVBox(
		widget.NewLabel(i18n.T("browser.availability.style")), c.style,
		widget.NewLabel(i18n.T("browser.availability.click")), c.click,
		widget.NewLabel(i18n.T("browser.availability.blacklist")), c.blacklist,
	)
	title := widget.NewLabelWithStyle(i18n.T("browser.availability.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	box := container.NewVBox(
		widget.NewSeparator(),
		title,
		showRow,
		form,
		currentRow,
		titleRow,
		cardNote(i18n.T("browser.availability.hint")),
	)
	return box, c
}

// wrappedCheckRow — чекбокс с подписью в переносимой надписи: длинная
// подпись на русском не должна растягивать экран настроек шире телефона.
func wrappedCheckRow(label string, check *widget.Check) fyne.CanvasObject {
	l := widget.NewLabel(label)
	l.Wrapping = fyne.TextWrapWord
	return container.NewBorder(nil, nil, check, nil, l)
}
