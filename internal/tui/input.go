package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// input is one line of text being typed.
type input struct {
	r []rune
	c int // the cursor, in runes
}

func newInput(s string) input { r := []rune(s); return input{r, len(r)} }

func (in *input) String() string { return string(in.r) }

func (in *input) insert(s string) {
	// One line: a pasted line break is a space.
	add := []rune(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s))
	in.r = append(in.r[:in.c:in.c], append(add, in.r[in.c:]...)...)
	in.c += len(add)
}

// key edits the line, and reports whether the key was one of its own.
func (in *input) key(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "left", "ctrl+b":
		in.c = max(0, in.c-1)
	case "right", "ctrl+f":
		in.c = min(len(in.r), in.c+1)
	case "home", "ctrl+a":
		in.c = 0
	case "end", "ctrl+e":
		in.c = len(in.r)
	case "backspace":
		if in.c > 0 {
			in.r = append(in.r[:in.c-1:in.c-1], in.r[in.c:]...)
			in.c--
		}
	case "delete", "ctrl+d":
		if in.c < len(in.r) {
			in.r = append(in.r[:in.c:in.c], in.r[in.c+1:]...)
		}
	case "ctrl+u":
		in.r, in.c = in.r[in.c:], 0
	case "ctrl+w", "alt+backspace":
		i := in.c
		for i > 0 && in.r[i-1] == ' ' {
			i--
		}
		for i > 0 && in.r[i-1] != ' ' {
			i--
		}
		in.r, in.c = append(in.r[:i:i], in.r[in.c:]...), i
	default:
		if k.Text == "" {
			return false
		}
		in.insert(k.Text)
	}
	return true
}

// view is the line in w cells with the cursor in it. mask turns the text
// into what may be shown, rune for rune.
func (in *input) view(w int, mask func(string) string) string {
	s := in.String()
	if mask != nil {
		s = mask(s)
	}
	r := []rune(s)
	c := min(in.c, len(r))
	left, right := string(r[:c]), string(r[c:])
	if lw := ansi.StringWidth(left); lw > w-1 {
		left = "…" + ansi.TruncateLeft(left, lw-(w-2), "")
	}
	return left + "▏" + ansi.Truncate(right, max(0, w-1-ansi.StringWidth(left)), "…")
}
