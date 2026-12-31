package status

import (
	"strings"
	"testing"
	"time"

	"socks-bridge/internal/tor"
)

func TestView(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		s       Status
		title   string
		text    string
		details string
		bar     Bar
	}{
		"connecting": {Status{Phase: tor.Connecting, Progress: 45, Updated: now},
			"Подключается: 45%", "до получаса", "Версия 1.2", Bar{Percent: 45}},
		"with warning": {Status{Phase: tor.Connecting, Updated: now, Warning: "clock skew"},
			"Подключается: 0%", "до получаса", "Версия 1.2\nПоследнее предупреждение: clock skew", Bar{}},
		"publishing": {Status{Phase: tor.Publishing, Progress: 100, Updated: now},
			"Почти готово", "минуту-две", "Версия 1.2", Bar{Busy: true}},
		"lost": {Status{Phase: tor.Lost, Progress: 100, Updated: now},
			"Нет связи", "подключится сама", "Версия 1.2", Bar{Busy: true}},
		"ready": {Status{Warning: "old", Phase: tor.Ready, Progress: 100, Updated: now, Open: 3, Bytes: 5 << 20},
			"Подключено", "Всё работает", "Версия 1.2", Bar{Percent: 100}},
		"hung": {Status{Phase: tor.Ready, Updated: now.Add(-time.Hour)},
			"Не работает", "не отвечает", "Версия 1.2", Bar{Percent: 100, Failed: true}},
	} {
		c.s.Version = "1.2"
		v := c.s.View(now)
		if v.Title != c.title || !strings.Contains(v.Text, c.text) || v.Details != c.details || v.Bar != c.bar {
			t.Errorf("%s: %+v", name, v)
		}
		if v.Ready() != (name == "ready") {
			t.Errorf("%s: Ready() = %v", name, v.Ready())
		}
		open, traffic := "", ""
		if v.Ready() {
			open, traffic = "3", "5,0 МБ"
		}
		if v.Open != open || v.Traffic != traffic {
			t.Errorf("%s: connections %q, transferred %q", name, v.Open, v.Traffic)
		}
		if b := v.Broken("broken"); b.Text != "broken" || b.Ready() || b.Open != "" || b.Traffic != "" || b.Details != v.Details {
			t.Errorf("%s: Broken() = %+v", name, b)
		}
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{
		0:               "0 КБ",
		700:             "1 КБ",
		999 << 10:       "999 КБ",
		1000 << 10:      "1,0 МБ",
		12<<20 + 400000: "12,4 МБ",
		250 << 20:       "250 МБ",
		3 << 30:         "3,0 ГБ",
		5000 << 40:      "5000 ТБ",
	} {
		if got := size(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
