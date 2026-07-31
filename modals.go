package main

import (
	"os"
	"strings"
	"unicode/utf8"
)

// One text prompt and one chooser, reused by every action. Adding a feature
// should not mean adding a screen.

func drawModal(x, y, w, h int, title, accent string) {
	pad := w - visibleLen(title) - 5
	if pad < 0 {
		pad = 0
	}
	writeAt(x, y, style("╭─ ", accent, bold)+style(title, accent, bold)+style(" "+strings.Repeat("─", pad)+"╮", accent, bold))
	fill := strings.Repeat(" ", w-2)
	for r := 1; r < h-1; r++ {
		writeAt(x, y+r, style("│", accent, bold)+fill+style("│", accent, bold))
	}
	writeAt(x, y+h-1, style("╰"+strings.Repeat("─", w-2)+"╯", accent, bold))

	shadow := style("░", tnShadow)
	for dy := 1; dy <= h; dy++ {
		writeAt(x+w, y+dy, shadow)
	}
	writeAt(x+1, y+h, style(strings.Repeat("░", w), tnShadow))
}

// promptText asks for a single line. Returns false if the user pressed Esc.
func (a *app) promptText(title, label, initial string) (string, bool) {
	value := initial
	cursor := utf8.RuneCountInString(value)
	for {
		a.render()
		width, height := terminalSize()
		w := min(66, max(40, width-8))
		h := 8
		x, y := (width-w)/2, (height-h)/2
		drawModal(x, y, w, h, truncate(title, w-8), tnCyan)

		writeAt(x+3, y+2, style(label, bold, tnBlue))
		shown := value
		if shown == "" {
			shown = style("…", dim)
		}
		writeAt(x+3, y+4, inputField(w-6, plain(shown), true, value == "", cursor))
		writeAt(x+3, y+6, style("Enter", tnGreen, bold)+style(" confirm  ", tnComment)+style("Esc", tnRed, bold)+style(" cancel", tnComment))

		flush()
		event, err := readEvent(os.Stdin)
		if err != nil {
			return "", false
		}
		switch ev := event.(type) {
		case rune:
			value, cursor = insertRuneAt(value, ev, cursor)
		case string:
			switch ev {
			case "enter":
				return strings.TrimSpace(value), true
			case "esc", "ctrl-c":
				return "", false
			case "backspace":
				value, cursor = deleteRuneAt(value, cursor)
			case "left":
				cursor = max(0, cursor-1)
			case "right":
				cursor = min(utf8.RuneCountInString(value), cursor+1)
			}
		}
	}
}

type binding struct{ key, what string }

var helpBindings = []struct {
	section string
	keys    []binding
}{
	{"Find", []binding{
		{"/", "search name, user, host, key, options"},
		{"#tag", "inside search: show only hosts with that tag"},
		{"↑↓", "move    PgUp/PgDn  jump    Esc  clear search"},
	}},
	{"Connect", []binding{
		{"Enter", "run ssh for the selected host"},
		{"c", "check whether the host is reachable"},
	}},
	{"Manage", []binding{
		{"n", "new host"},
		{"e", "edit host"},
		{"y", "duplicate host"},
		{"d", "delete host"},
		{"g", "edit tags"},
		{"p", "pin to the top"},
		{"r", "reload ~/.ssh/config"},
	}},
	{"Other", []binding{
		{"t", "cycle theme"},
		{"?", "this help"},
		{"q", "quit"},
	}},
}

func (a *app) showHelp() {
	for {
		a.render()
		width, height := terminalSize()
		w := min(72, max(52, width-8))
		h := min(height-2, 30)
		x, y := (width-w)/2, max(1, (height-h)/2)
		drawModal(x, y, w, h, "Keys", tnBlue)

		row := y + 1
		for _, group := range helpBindings {
			if row >= y+h-2 {
				break
			}
			writeAt(x+3, row, style(group.section, bold, tnYellow))
			row++
			for _, b := range group.keys {
				if row >= y+h-2 {
					break
				}
				writeAt(x+5, row, style(pad(b.key, 7), tnGreen, bold)+style(truncate(b.what, w-14), tnComment))
				row++
			}
		}
		writeAt(x+3, y+h-2, style(truncate("Your ~/.ssh/config is the source of truth — edits keep its comments and layout.", w-6), dim, italic))

		flush()
		event, err := readEvent(os.Stdin)
		if err != nil {
			return
		}
		if key, ok := event.(string); ok && (key == "esc" || key == "enter" || key == "ctrl-c") {
			return
		}
		if r, ok := event.(rune); ok && (r == 'q' || r == '?') {
			return
		}
	}
}
