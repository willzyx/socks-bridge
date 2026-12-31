package status

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"socks-bridge/internal/tor"
)

// View is the status in words for someone who does not know what Tor is.
type View struct {
	Title   string
	Text    string
	Details string // for whoever will investigate if something does not work
	Bar     Bar

	// Filled in only when everything is connected.
	Open    string // open connections
	Traffic string // transferred
}

// Ready reports that everything is connected and working.
func (v View) Ready() bool { return v.Bar == Bar{Percent: 100} }

// Bar is the bar under the text.
type Bar struct {
	Percent int
	Busy    bool // how much is left is unknown: the bar just runs
	Failed  bool // red
}

// Broken is the same view, but with a message that the program is not working.
func (v View) Broken(text string) View {
	return View{Title: "Не работает", Text: text, Details: v.Details, Bar: Bar{Percent: 100, Failed: true}}
}

// View describes the status at the moment now.
func (s Status) View(now time.Time) View {
	var v View
	switch {
	case now.Sub(s.Updated) > expires:
		v = v.Broken("Программа запущена, но не отвечает. Перезагрузите компьютер.")
	case s.Phase == tor.Ready:
		v = View{
			Title:   "Подключено",
			Text:    "Всё работает, делать ничего не нужно.",
			Bar:     Bar{Percent: 100},
			Open:    strconv.FormatInt(s.Open, 10),
			Traffic: size(s.Bytes),
		}
	case s.Phase == tor.Publishing:
		v = View{
			Title: "Почти готово",
			Text:  "Подключение установлено, адрес начнёт работать через минуту-две.",
			Bar:   Bar{Busy: true},
		}
	case s.Phase == tor.Lost:
		v = View{
			Title: "Нет связи",
			Text:  "Проверьте, работает ли интернет на этом компьютере. Программа подключится сама.",
			Bar:   Bar{Busy: true},
		}
	default:
		v = View{
			Title: fmt.Sprintf("Подключается: %d%%", s.Progress),
			Text:  "В первый раз это может занять до получаса.",
			Bar:   Bar{Percent: s.Progress},
		}
	}
	v.Details = "Версия " + s.Version
	// When everything works, past warnings are only confusing.
	if s.Warning != "" && s.Phase != tor.Ready {
		v.Details += "\nПоследнее предупреждение: " + s.Warning
	}
	return v
}

// size formats a number of bytes the way Explorer does: 1 KB = 1024 bytes.
func size(n int64) string {
	units := []string{"КБ", "МБ", "ГБ", "ТБ"}
	value := float64(n) / 1024
	for len(units) > 1 && value >= 1000 {
		value /= 1024
		units = units[1:]
	}
	digits := 1
	if units[0] == "КБ" || value >= 100 {
		digits = 0
	}
	return strings.Replace(fmt.Sprintf("%.*f %s", digits, value, units[0]), ".", ",", 1)
}
