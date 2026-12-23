package tui

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Colour says state and nothing else does it alone: every state has a mark
// of its own, a gauge's used part is a heavier line, and the selected row
// carries a bar. So NO_COLOR, which bubbletea applies to what is drawn
// here, loses nothing.
type theme struct {
	accent, good, warn, bad, mute, line, sel color.Color
	// known is whether the terminal said what its background is. Until it
	// does, the selection is reverse video, which reads on any.
	known bool
}

func newTheme(dark, known bool) theme {
	pick := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color { return pick(lipgloss.Color(light), lipgloss.Color(dark)) }
	return theme{accent: c("#1F6F97", "#6CB6D9"), good: c("#3F7D20", "#94C46B"), warn: c("#8F5F00", "#E3B25E"),
		bad: c("#B3372B", "#EC7F73"), mute: c("#66707A", "#838C97"), line: c("#C9D0D7", "#3C434C"), sel: c("#DFE8F0", "#29323D"), known: known}
}

var plain = lipgloss.NewStyle()

func fg(c color.Color) lipgloss.Style { return plain.Foreground(c) }

func (t theme) dim(s string) string    { return fg(t.mute).Render(s) }
func (t theme) strong(s string) string { return plain.Bold(true).Render(s) }
func (t theme) rule(w int) string      { return fg(t.line).Render(strings.Repeat("─", max(1, w))) }

// cell is one piece of a row: text, its width (0: the text's own), style.
type cell struct {
	t     string
	w     int
	s     lipgloss.Style
	right bool
}

// width is a line's width on screen: cells, escape sequences not counted.
func width(s string) int { return ansi.StringWidth(s) }

// truncate cuts text to w cells, ending in … when it cuts.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// midTruncate cuts text to w cells from the middle, keeping both ends:
// "~/DEV/…/deep/folder".
func midTruncate(s string, w int) string {
	sw := width(s)
	if sw <= w {
		return s
	}
	if w <= 1 {
		return "…"
	}
	head := (w - 1) / 2
	tail := w - 1 - head
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, sw-tail, "")
}

func pad(s string, w int) string { return s + strings.Repeat(" ", max(0, w-width(s))) }

// fit cuts and pads a line to exactly w cells.
func fit(s string, w int) string { return pad(truncate(s, w), w) }

// row draws cells on one line of w cells, marked when it is selected.
func (t theme) row(w int, sel bool, cells ...cell) string {
	st := func(s lipgloss.Style) lipgloss.Style {
		switch {
		case !sel:
			return s
		case !t.known:
			return s.Reverse(true)
		}
		return s.Background(t.sel)
	}
	var b strings.Builder
	used := 1
	if sel {
		b.WriteString(st(fg(t.accent)).Render("▌"))
	} else {
		b.WriteString(" ")
	}
	for _, c := range cells {
		cw := c.w
		if cw == 0 {
			cw = width(c.t)
		}
		if cw = min(cw, w-used); cw <= 0 {
			continue
		}
		s := truncate(c.t, cw)
		gap := strings.Repeat(" ", cw-width(s))
		if c.right {
			s = gap + s
		} else {
			s += gap
		}
		b.WriteString(st(c.s).Render(s))
		used += cw
	}
	if used < w {
		b.WriteString(st(plain).Render(strings.Repeat(" ", w-used)))
	}
	return b.String()
}

func render(cells []cell) string {
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(c.s.Render(c.t))
	}
	return b.String()
}

func (t theme) level(used float64) color.Color {
	switch {
	case used >= 90:
		return t.bad
	case used >= 70:
		return t.warn
	}
	return t.good
}

// gauge is a thin bar of w cells: heavy for what is used, light for the rest.
func (t theme) gauge(used float64, w int) []cell {
	n := max(0, min(w, int(math.Round(used/100*float64(w)))))
	if used > 0 && n == 0 {
		n = 1
	}
	return []cell{{strings.Repeat("━", n), 0, fg(t.level(used)), false}, {strings.Repeat("─", w-n), 0, fg(t.line), false}}
}

// window is the first of n rows to draw in h lines so that cur shows.
func window(n, cur, h int) int {
	if n <= h {
		return 0
	}
	return max(0, min(cur-h/2, n-h))
}

// block is lines as exactly h lines of w cells.
func block(lines []string, w, h int) []string {
	out := make([]string, max(0, h))
	for i := range out {
		if i < len(lines) {
			out[i] = fit(lines[i], w)
		} else {
			out[i] = strings.Repeat(" ", max(0, w))
		}
	}
	return out
}

// beside puts two blocks next to each other, a rule between them.
func (t theme) beside(l, r []string, lw, rw, h int) []string {
	l, r = block(l, lw, h), block(r, rw, h)
	bar := fg(t.line).Render("│")
	for i := range l {
		l[i] += bar + " " + r[i]
	}
	return l
}

func (t theme) box(lines []string, w int) string {
	return plain.Border(lipgloss.RoundedBorder()).BorderForeground(t.accent).Padding(0, 2).Width(w).
		Render(strings.Join(lines, "\n"))
}

func wrap(s string, w int) []string { return strings.Split(ansi.Wrap(s, max(1, w), ""), "\n") }

// since is a compact age: 45s, 12m, 3h, 2d.
func since(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// until is a wait, whatever the time zone: 25m, 1h 20m, 2d 21h.
func until(d time.Duration) string {
	d = max(0, d.Round(time.Minute))
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h >= 24:
		return fmt.Sprintf("%dd %dh", h/24, h%24)
	case h > 0:
		return fmt.Sprintf("%dh %02dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// bytesWord is a size on disk: 512 B, 3.4 MB.
func bytesWord(n int64) string {
	f, u := float64(n), "B"
	for _, x := range []string{"kB", "MB", "GB"} {
		if f < 1000 {
			break
		}
		f, u = f/1000, x
	}
	if u == "B" || f >= 100 {
		return fmt.Sprintf("%.0f %s", f, u)
	}
	return fmt.Sprintf("%.1f %s", f, u)
}
