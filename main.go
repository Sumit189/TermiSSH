package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type mode int

const (
	modeList mode = iota
	modeSearch
	modeAdd
	modeEdit
	modeDeleteConfirm
)

type app struct {
	configPath    string
	favoritesPath string
	themePath     string
	historyPath   string
	activeTheme   int
	hosts         []HostEntry
	filtered      []HostEntry
	favorites     map[string]bool
	history       map[string]time.Time
	selected      int
	scroll        int
	query         string
	mode          mode
	message       string
	inputs        []field
	active        int
	termState     *termios
	quit          bool
	connectTo     string
	phase         float64
	editAlias     string
	pendingDelete string
}

type field struct {
	label  string
	value  string
	cursor int
}

type mouseEvent struct {
	x int
	y int
}

// version is overridden at build time: -ldflags "-X main.version=1.2.0".
var version = "dev"

const usage = `TermiSSH — a manager for your ~/.ssh/config.

Usage:
  termissh              browse, search and manage your hosts
  termissh <search>     open with the list already filtered
  termissh <path>       manage a config file other than ~/.ssh/config

Options:
  -h, --help            show this help
  -v, --version         show the version

Press ? inside the app for the key bindings.
`

func main() {
	// `termissh` opens the list; `termissh db` opens it already filtered to
	// "db". An argument that names a real file is still treated as the config
	// to manage, which is how this flag-less CLI has always worked.
	configPath, query := defaultConfigPath(), ""
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help", "help":
			fmt.Print(usage)
			return
		case "-v", "--version", "version":
			fmt.Println("termissh " + version)
			return
		}
		if _, err := os.Stat(os.Args[1]); err == nil {
			configPath = os.Args[1]
		} else {
			query = strings.Join(os.Args[1:], " ")
		}
	}
	a := &app{
		configPath:    configPath,
		favoritesPath: defaultFavoritesPath(configPath),
		themePath:     defaultThemePath(configPath),
		historyPath:   defaultHistoryPath(configPath),
		favorites:     make(map[string]bool),
		history:       make(map[string]time.Time),
		query:         query,
	}
	if err := a.loadTheme(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := a.loadFavorites(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// History only orders the list: a broken sidecar must never stop the app
	// from showing hosts.
	a.history, _ = LoadHistory(a.historyPath)
	if err := a.load(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := a.run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if a.connectTo != "" {
		// Leaving the alternate screen restores whatever the shell had before
		// TermiSSH ran, so ssh would otherwise start printing into the middle of
		// that. Hand it a clean screen; scrollback is left alone.
		fmt.Print("\x1b[2J\x1b[H")
		cmd := exec.Command("ssh", a.connectTo)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "ssh %s failed: %v\n", a.connectTo, err)
			os.Exit(1)
		}
	}
}

func (a *app) load() error {
	hosts, err := LoadHosts(a.configPath)
	if err != nil {
		return err
	}
	a.hosts = hosts
	a.applyFilter()
	return nil
}

func (a *app) loadFavorites() error {
	favorites, err := LoadFavorites(a.favoritesPath)
	if err != nil {
		return err
	}
	a.favorites = favorites
	return nil
}

func (a *app) run() error {
	if err := a.openTerminal(); err != nil {
		return err
	}
	defer a.closeTerminal()

	a.playIntro()

	a.render()
	for !a.quit && a.connectTo == "" {
		// Only an animated theme pays for frames; every other one waits.
		timeout := time.Second
		if a.animated() {
			timeout = backdropFrame
		}
		event, ok, err := readEventTimeout(os.Stdin, timeout)
		if err != nil {
			return err
		}
		if ok {
			a.handle(event)
		} else {
			if !a.animated() {
				continue
			}
			a.phase += backdropStep
		}
		a.render()
	}
	return nil
}

// openTerminal and closeTerminal are a matched pair: raw mode + alternate
// screen + mouse tracking on, then all of it off again. Any feature that hands
// the terminal to another program brackets it with these.
func (a *app) openTerminal() error {
	state, err := makeRaw(os.Stdin.Fd())
	if err != nil {
		return err
	}
	a.termState = state
	out.WriteString("\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h")
	flush()
	return nil
}

func (a *app) closeTerminal() {
	out.WriteString("\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l")
	flush()
	restore(os.Stdin.Fd(), a.termState)
}

func (a *app) applyFilter() {
	type result struct {
		host  HostEntry
		score int
	}
	results := make([]result, 0, len(a.hosts))
	a.filtered = a.filtered[:0]
	for _, host := range a.hosts {
		if score := host.SearchScore(a.query); score > 0 {
			results = append(results, result{host: host, score: score})
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		leftPinned := a.isPinned(results[i].host.Alias)
		rightPinned := a.isPinned(results[j].host.Alias)
		if leftPinned != rightPinned {
			return leftPinned
		}
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		// Same relevance: the host you used most recently is the one you
		// probably want, so it wins over alphabetical order.
		leftUsed, rightUsed := a.history[results[i].host.Alias], a.history[results[j].host.Alias]
		if !leftUsed.Equal(rightUsed) {
			return leftUsed.After(rightUsed)
		}
		return strings.ToLower(results[i].host.Alias) < strings.ToLower(results[j].host.Alias)
	})
	for _, result := range results {
		a.filtered = append(a.filtered, result.host)
	}
	if a.selected >= len(a.filtered) {
		a.selected = len(a.filtered) - 1
	}
	if a.selected < 0 {
		a.selected = 0
	}
}

func (a *app) render() {
	defer flush()
	width, height := terminalSize()
	if width < 82 || height < 24 {
		clear()
		writeAt(2, 2, style("◆ ", tnYellow, bold)+style("TermiSSH", tnCyan, bold))
		writeAt(2, 4, style("Terminal too small — ", dim)+style(fmt.Sprintf("%d×%d", width, height), tnRed, bold)+style(" (need 82×24)", dim))
		return
	}
	clear()
	resetOccupancy(width, height)

	if a.mode == modeAdd || a.mode == modeEdit {
		a.renderForm(width, height)
		return
	}

	a.renderHeader(width)
	a.renderShell(width, height)

	if a.mode == modeDeleteConfirm {
		a.renderDeleteConfirmModal(width, height)
	}

	// Drawn last so it can see which cells the interface left empty.
	a.renderBackdrop(width, height)
}

func (a *app) renderDeleteConfirmModal(width, height int) {
	modalW := 54
	modalH := 7
	x := (width - modalW) / 2
	y := (height - modalH) / 2

	// Draw border and fill background to overlay opaque
	borderRight := strings.Repeat("─", modalW-20)
	writeAt(x, y, style("╭─ ", tnRed, bold)+style("Confirm Deletion", tnRed, bold)+style(" "+borderRight+"╮", tnRed, bold))

	fill := strings.Repeat(" ", modalW-2)
	for r := 1; r < modalH-1; r++ {
		writeAt(x, y+r, style("│", tnRed, bold)+fill+style("│", tnRed, bold))
	}

	writeAt(x, y+modalH-1, style("╰"+strings.Repeat("─", modalW-2)+"╯", tnRed, bold))

	// Message content
	msg1 := "Are you sure you want to delete host:"
	writeAt(x+(modalW-visibleLen(msg1))/2, y+2, msg1)

	aliasText := style(a.pendingDelete, tnCyan, bold)
	aliasLen := visibleLen(a.pendingDelete)
	writeAt(x+(modalW-aliasLen)/2, y+3, aliasText)

	// Buttons
	buttons := style("[y]", tnRed, bold) + style(" Delete", tnComment) + "   " + style("[n]", tnGreen, bold) + style(" Cancel", tnComment)
	writeAt(x+(modalW-visibleLen(buttons))/2, y+5, buttons)

	// High-fidelity drop shadow
	sh := style("░", tnShadow)
	for dy := 1; dy <= modalH; dy++ {
		writeAt(x+modalW, y+dy, sh)
	}
	writeAt(x+1, y+modalH, style(strings.Repeat("░", modalW), tnShadow))
}

func (a *app) renderHeader(width int) {
	// GH Dark top bar: solid blue line
	barColors := []string{tnBlue, tnBlue, tnBlue, tnBlue, tnBlue, tnBlue, tnBlue, tnBlue, tnBlue}
	writeAt(1, 1, gradientBar(width, barColors, '▄'))

	brand := style("◆ ", tnYellow, bold) + style("TermiSSH", tnBlue, bold)
	writeAt(3, 2, brand)
	writeAt(16, 2, style("SSH workspace", dim, italic))

	stats := []string{
		chip(fmt.Sprintf("%d hosts", len(a.hosts)), tnBlue),
		chip(fmt.Sprintf("%d pinned", a.favoriteCount()), tnBlue),
		chip("~/.ssh/config", dim),
	}
	x := width - 3
	for i := len(stats) - 1; i >= 0; i-- {
		x -= visibleLen(stats[i])
		writeAt(x, 2, stats[i])
		x -= 1
	}
	// Separator fading blue → gray
	sepColors := []string{tnBlue, tnBlue, tnGray, tnGray, tnGray}
	writeAt(3, 3, gradientBar(max(0, width-6), sepColors, '─'))
}

func (a *app) renderShell(width, height int) {
	leftW := min(48, max(38, width/3+2))
	rightX := leftW + 4
	rightW := width - rightX - 2
	panelTop := 5
	panelH := height - 8

	search := a.query
	if search == "" {
		search = "name, user, ip, key, proxy..."
	}
	drawBoxWithShadow(2, panelTop, leftW, panelH, " Hosts ")
	writeAt(4, panelTop+2, searchPill(leftW-4, search, a.mode == modeSearch))
	writeAt(4, panelTop+4, style("Inventory", bold, tnBlue))
	writeAt(leftW-14, panelTop+4, style(fmt.Sprintf("%d match", len(a.filtered)), tnComment))

	visibleRows := max(1, (panelH-9)/3)
	a.clampScroll(visibleRows)
	for i := 0; i < visibleRows; i++ {
		idx := a.scroll + i
		y := panelTop + 6 + i*3
		if idx >= len(a.filtered) {
			writeAt(5, y, style("·", dim))
			continue
		}
		host := a.filtered[idx]
		a.renderHostRow(4, y, leftW-4, host, idx == a.selected)
	}

	if a.selectedHost() != nil {
		drawBoxAccent(rightX, panelTop, rightW, panelH, " Connection ", tnCyan)
	} else {
		drawBoxWithShadow(rightX, panelTop, rightW, panelH, " Connection ")
	}
	a.renderDetails(rightX+2, panelTop+2, rightW-4, panelH-4)

	// Dark footer bar
	writeAt(1, height-2, style(strings.Repeat(" ", width), tnBgBar))
	footer := actionBar([]string{"Enter connect", "n new", "e edit", "d del", "g tags", "/ find", "? keys", "q quit"})
	if a.mode == modeSearch {
		footer = actionBar([]string{"type", "Backspace", "Esc close", "Enter close"})
	} else if a.mode == modeDeleteConfirm {
		footer = actionBar([]string{"y delete", "n cancel", "Esc cancel"})
	}
	writeAt(3, height-2, footer)
	if a.message != "" {
		isDanger := a.mode == modeDeleteConfirm || strings.Contains(strings.ToLower(a.message), "failed") || strings.Contains(strings.ToLower(a.message), "error")
		writeAt(3, height-4, toast(a.message, width-6, isDanger))
	}
}

func (a *app) renderHostRow(x, y, width int, host HostEntry, selected bool) {
	pin := " "
	pinStyle := dim
	if a.isPinned(host.Alias) {
		pin = "★"
		pinStyle = tnYellow
	}
	port := host.Port
	if port == "" {
		port = "22"
	}
	user := valueOr(host.User, "default")
	hostName := valueOr(host.HostName, host.Alias)
	aliasW := max(8, width-14)
	nameLine := style(pin, pinStyle) + " " + style(truncate(host.Alias, aliasW), bold, tnFg)
	meta := truncate(fmt.Sprintf("%s  :%s", hostName, port), max(8, width-4))
	userLine := style("  "+truncate(user, max(6, width/3)), tnGreen) + style("  "+meta, tnComment)

	if selected {
		writeAt(x, y, style(pad("▌ "+plain(host.Alias), width), tnBgSel, bold, tnCyan))
		writeAt(x, y+1, style(pad("  "+truncate(host.Destination(), width-4), width), tnBgSel, tnBlue))
		writeAt(x, y+2, style(pad("  ↵ connect", width), tnBgSel, tnComment))
		return
	}
	if len(host.Tags) > 0 {
		tags := truncate(strings.Join(host.Tags, " "), max(6, width/3))
		nameLine = style(pin, pinStyle) + " " + style(truncate(host.Alias, max(4, aliasW-visibleLen(tags)-2)), bold, tnFg) + " " + style(tags, tnPurple)
	}
	writeAt(x, y, nameLine)
	writeAt(x, y+1, userLine)
	writeAt(x, y+2, style(strings.Repeat("─", max(0, width-2)), tnGray))
}

func (a *app) renderDetails(x, y, width int, maxH int) {
	host := a.selectedHost()
	if host == nil {
		writeAt(x, y, style("No hosts yet", bold, tnCyan))
		writeAt(x, y+2, style("Press ", dim)+style("n", tnYellow, bold)+style(" to create your first SSH entry.", dim))
		return
	}

	badge := chip("not pinned", dim)
	if a.isPinned(host.Alias) {
		badge = chip("★ favorite", tnYellow)
	}
	writeAt(x, y, style(truncate(host.Alias, max(1, width-visibleLen(badge)-2)), bold, tnCyan))
	writeAt(x+width-visibleLen(badge), y, badge)
	writeAt(x, y+2, commandPreview(width, "ssh "+host.Alias))
	if maxH < 13 {
		writeAt(x, y+5, metricLine(width, "Host", valueOr(host.HostName, "-")))
		writeAt(x, y+7, metricLine(width, "User", valueOr(host.User, "default")))
		return
	}

	writeAt(x, y+5, style("Profile", bold, tnBlue))
	writeAt(x, y+6, style(strings.Repeat("─", width), tnGray))
	writeAt(x, y+8, metricLine(width, "Destination", valueOr(host.Destination(), "-")))
	writeAt(x, y+10, metricLine(width, "HostName", valueOr(host.HostName, "-")))
	writeAt(x, y+12, metricLine(width, "User", valueOr(host.User, "default")))
	if maxH < 18 {
		return
	}
	writeAt(x, y+14, metricLine(width, "Port", valueOr(host.Port, "22")))
	writeAt(x, y+16, metricLine(width, "Identity", valueOr(host.IdentityFile, "default agent/key")))
	writeAt(x, y+18, metricLine(width, "Last used", lastUsed(a.history[host.Alias])))
	optionY := y + 21
	if len(host.Tags) > 0 {
		writeAt(x, y+20, metricLine(width, "Tags", strings.Join(host.Tags, ", ")))
		optionY = y + 23
	}

	if maxH >= optionY-y+6 {
		options := extraOptions(*host)
		writeAt(x, optionY, style("SSH options", bold, tnBlue))
		if len(options) > 0 {
			for i, option := range options {
				if i >= 3 {
					writeAt(x, optionY+2+i, style(fmt.Sprintf("+ %d more", len(options)-i), dim))
					break
				}
				writeAt(x, optionY+2+i, style("• ", tnBlue)+style(truncate(option, width-2), tnComment))
			}
		} else {
			writeAt(x, optionY+2, style("No extra options in this Host block", dim))
		}
	}
}

func (a *app) selectedHost() *HostEntry {
	if len(a.filtered) == 0 || a.selected < 0 || a.selected >= len(a.filtered) {
		return nil
	}
	return &a.filtered[a.selected]
}

func (a *app) favoriteCount() int {
	count := 0
	for _, host := range a.hosts {
		if a.isPinned(host.Alias) {
			count++
		}
	}
	return count
}

func (a *app) renderForm(width, height int) {
	clear()
	// Top gradient bar
	barColors := []string{tnBlue, tnBlue, tnBlue, tnPurple, tnPurple, tnPurple, tnBlue, tnBlue, tnBlue}
	writeAt(1, 1, gradientBar(width, barColors, '▄'))

	title := "New SSH Entry"
	boxTitle := " Create Host "
	accent := tnGreen
	if a.mode == modeEdit {
		title = "Edit SSH Entry"
		boxTitle = " Edit Host "
		accent = tnYellow
	}
	logoColors := []string{tnBlue, tnBlue, tnBlue, tnLavend, tnBlue, tnBlue, tnBlue}
	writeAt(3, 2, style("◆ ", tnYellow, bold)+gradientText("TermiSSH", logoColors))
	writeAt(3, 4, style(title, bold, accent))
	writeAt(3, 5, style("Build a clean SSH profile. Required fields are Alias and HostName.", dim, italic))

	formW := min(82, width-6)
	spacing := formSpacing(height, len(a.inputs))
	formH := (len(a.inputs)-1)*spacing + 5
	drawBoxAccent(3, 7, formW, formH, boxTitle, accent)
	for i, input := range a.inputs {
		y := 9 + i*spacing
		label := input.label
		value := input.value
		empty := false
		if value == "" {
			value = placeholder(label)
			empty = true
		}
		writeAt(6, y, fieldLabel(label, i == a.active))
		line := inputField(formW-24, value, i == a.active, empty, input.cursor)
		writeAt(22, y, line)
	}

	// Draw active hint at the bottom inside the box
	activeInput := a.inputs[a.active]
	hintY := 7 + formH - 2
	writeAt(6, hintY, style("Hint: ", bold, accent)+style(fieldHint(activeInput.label), dim))

	footer := actionBar([]string{"Tab next", "Shift+Tab prev", "Enter save", "Esc cancel"})
	writeAt(1, height-2, style(strings.Repeat(" ", width), tnBgBar))
	writeAt(3, height-2, footer)
	if a.message != "" {
		isDanger := strings.Contains(strings.ToLower(a.message), "failed") || strings.Contains(strings.ToLower(a.message), "error")
		writeAt(3, height-4, toast(a.message, width-6, isDanger))
	}
}

// formSpacing gives each field a blank line when the terminal is tall enough,
// and packs them one per row when it is not. Keeps the box above the footer.
func formSpacing(height, fields int) int {
	if 7+(fields-1)*2+5 <= height-4 {
		return 2
	}
	return 1
}

func (a *app) clampScroll(visibleRows int) {
	if a.selected < a.scroll {
		a.scroll = a.selected
	}
	if a.selected >= a.scroll+visibleRows {
		a.scroll = a.selected - visibleRows + 1
	}
	if a.scroll < 0 {
		a.scroll = 0
	}
}

func (a *app) handle(event any) {
	switch ev := event.(type) {
	case mouseEvent:
		a.handleMouse(ev)
	case string:
		a.handleKey(ev)
	case rune:
		a.handleRune(ev)
	}
}

func (a *app) handleMouse(ev mouseEvent) {
	if a.mode == modeList {
		panelTop := 4
		rowStart := panelTop + 6
		if ev.y < rowStart {
			return
		}
		idx := a.scroll + (ev.y-rowStart)/2
		if idx >= 0 && idx < len(a.filtered) {
			a.selected = idx
			a.connect()
		}
		return
	}

	if a.mode == modeAdd || a.mode == modeEdit {
		_, height := terminalSize()
		spacing := formSpacing(height, len(a.inputs))
		for i := 0; i < len(a.inputs); i++ {
			if y := 9 + i*spacing; ev.y >= y && ev.y < y+spacing {
				a.active = i
				break
			}
		}
	}
}

func (a *app) handleKey(key string) {
	switch a.mode {
	case modeAdd, modeEdit:
		a.handleFormKey(key)
	case modeSearch:
		a.handleSearchKey(key)
	case modeDeleteConfirm:
		a.handleDeleteConfirmKey(key)
	default:
		a.handleListKey(key)
	}
}

func (a *app) handleDeleteConfirmKey(key string) {
	switch key {
	case "esc":
		a.mode = modeList
		a.pendingDelete = ""
		a.message = "deletion cancelled"
	case "ctrl-c":
		a.quit = true
	}
}

func (a *app) handleRune(r rune) {
	switch a.mode {
	case modeAdd, modeEdit:
		activeField := &a.inputs[a.active]
		activeField.value, activeField.cursor = insertRuneAt(activeField.value, r, activeField.cursor)
	case modeSearch:
		a.query += string(r)
		a.applyFilter()
	case modeDeleteConfirm:
		switch r {
		case 'y', 'Y':
			a.executeDelete()
		case 'n', 'N':
			a.mode = modeList
			a.pendingDelete = ""
			a.message = "deletion cancelled"
		}
	default:
		switch r {
		case 'q':
			a.quit = true
		case 'n':
			a.startAdd()
		case 'e':
			a.startEdit()
		case 'y':
			a.duplicateHost()
		case 'd':
			a.deleteSelected()
		case 'p':
			a.togglePin()
		case 'c':
			a.checkConnection()
		case 'g':
			a.editTags()
		case '?':
			a.showHelp()
		case '/':
			a.mode = modeSearch
		case 't':
			a.cycleTheme()
		case 'r':
			a.pendingDelete = ""
			if err := a.load(); err != nil {
				a.message = err.Error()
			} else {
				a.message = "reloaded"
			}
		}
	}
}

func (a *app) isPinned(alias string) bool {
	return a.favorites[alias]
}

func (a *app) togglePin() {
	if len(a.filtered) == 0 {
		return
	}
	alias := a.filtered[a.selected].Alias
	if a.favorites[alias] {
		delete(a.favorites, alias)
		a.message = "unpinned " + alias
	} else {
		a.favorites[alias] = true
		a.message = "pinned " + alias
	}
	if err := SaveFavorites(a.favoritesPath, a.favorites); err != nil {
		a.message = err.Error()
		return
	}
	a.applyFilter()
	for idx, host := range a.filtered {
		if host.Alias == alias {
			a.selected = idx
			break
		}
	}
}

func (a *app) handleListKey(key string) {
	switch key {
	case "ctrl-c":
		a.quit = true
	case "esc":
		if a.query != "" {
			a.query = ""
			a.applyFilter()
			a.message = "search cleared"
		}
	case "up":
		a.pendingDelete = ""
		if a.selected > 0 {
			a.selected--
		}
	case "down":
		a.pendingDelete = ""
		if a.selected < len(a.filtered)-1 {
			a.selected++
		}
	case "pgup":
		a.pendingDelete = ""
		a.selected = max(0, a.selected-10)
	case "pgdn":
		a.pendingDelete = ""
		a.selected = min(len(a.filtered)-1, a.selected+10)
	case "enter":
		a.connect()
	}
}

func (a *app) handleSearchKey(key string) {
	switch key {
	case "esc", "enter":
		a.mode = modeList
	case "backspace":
		a.query = trimLastRune(a.query)
		a.applyFilter()
	case "ctrl-c":
		a.quit = true
	}
}

func (a *app) handleFormKey(key string) {
	switch key {
	case "ctrl-c":
		a.quit = true
	case "esc":
		a.mode = modeList
		a.message = "entry unchanged"
	case "tab", "down":
		a.active = (a.active + 1) % len(a.inputs)
	case "shift-tab", "up":
		a.active--
		if a.active < 0 {
			a.active = len(a.inputs) - 1
		}
	case "backspace":
		activeField := &a.inputs[a.active]
		activeField.value, activeField.cursor = deleteRuneAt(activeField.value, activeField.cursor)
	case "left":
		activeField := &a.inputs[a.active]
		activeField.cursor--
		if activeField.cursor < 0 {
			activeField.cursor = 0
		}
	case "right":
		activeField := &a.inputs[a.active]
		runesLen := utf8.RuneCountInString(activeField.value)
		activeField.cursor++
		if activeField.cursor > runesLen {
			activeField.cursor = runesLen
		}
	case "enter":
		a.saveForm()
	}
}

// formLabels is the single source of truth for the edit form; the order here
// is the order saveForm reads them back in.
var formLabels = []string{"Alias", "HostName", "User", "Port", "IdentityFile", "Jump Host", "Tags", "Extra Options"}

func (a *app) startAdd() {
	a.mode = modeAdd
	a.editAlias = ""
	a.pendingDelete = ""
	a.active = 0
	a.inputs = make([]field, len(formLabels))
	for i, label := range formLabels {
		a.inputs[i] = field{label: label}
	}
	a.message = ""
}

func (a *app) startEdit() {
	host := a.selectedHost()
	if host == nil {
		return
	}
	a.mode = modeEdit
	a.editAlias = host.Alias
	a.pendingDelete = ""
	a.startAdd()
	a.mode = modeEdit
	a.fillForm(*host)
	a.message = ""
}

// fillForm loads a host into the form. ProxyJump is lifted out of RawOptions
// so a jump host is a labelled field instead of hand-written option syntax.
func (a *app) fillForm(host HostEntry) {
	options := make(map[string]string, len(host.RawOptions))
	jump := ""
	for key, value := range host.RawOptions {
		if strings.EqualFold(key, "ProxyJump") {
			jump = value
			continue
		}
		options[key] = value
	}
	values := []string{
		host.Alias, host.HostName, host.User, host.Port, host.IdentityFile,
		jump, strings.Join(host.Tags, ", "), formatExtraOptions(options),
	}
	for i := range a.inputs {
		if i < len(values) {
			a.inputs[i].value = values[i]
			a.inputs[i].cursor = utf8.RuneCountInString(values[i])
		}
	}
}

func (a *app) saveForm() {
	options := parseExtraOptions(a.inputs[7].value)
	for key := range options {
		if strings.EqualFold(key, "ProxyJump") {
			delete(options, key) // the Jump Host field owns this option
		}
	}
	if jump := strings.TrimSpace(a.inputs[5].value); jump != "" {
		options["ProxyJump"] = jump
	}
	host := HostEntry{
		Alias:        strings.TrimSpace(a.inputs[0].value),
		HostName:     strings.TrimSpace(a.inputs[1].value),
		User:         strings.TrimSpace(a.inputs[2].value),
		Port:         strings.TrimSpace(a.inputs[3].value),
		IdentityFile: strings.TrimSpace(a.inputs[4].value),
		Tags:         splitTags(a.inputs[6].value),
		RawOptions:   options,
	}
	if err := validateHost(host); err != nil {
		a.message = err.Error()
		return
	}
	if !a.promptSaveInTUI() {
		a.render()
		return
	}
	if a.mode == modeEdit {
		if err := UpdateHost(a.configPath, a.editAlias, host); err != nil {
			a.message = err.Error()
			return
		}
		if a.editAlias != host.Alias && a.favorites[a.editAlias] {
			delete(a.favorites, a.editAlias)
			a.favorites[host.Alias] = true
			_ = SaveFavorites(a.favoritesPath, a.favorites)
		}
	} else if err := AppendHost(a.configPath, host); err != nil {
		a.message = err.Error()
		return
	}
	if err := a.load(); err != nil {
		a.message = err.Error()
		return
	}
	a.query = host.Alias
	a.applyFilter()
	a.mode = modeList
	a.editAlias = ""
	a.message = "saved " + host.Alias
}

func (a *app) deleteSelected() {
	host := a.selectedHost()
	if host == nil {
		return
	}
	a.mode = modeDeleteConfirm
	a.pendingDelete = host.Alias
	a.message = "Delete host " + host.Alias + "? (y/n)"
}

func (a *app) executeDelete() {
	if a.pendingDelete == "" {
		a.mode = modeList
		return
	}
	alias := a.pendingDelete
	if err := DeleteHost(a.configPath, alias); err != nil {
		a.message = err.Error()
		a.mode = modeList
		a.pendingDelete = ""
		return
	}
	delete(a.favorites, alias)
	_ = SaveFavorites(a.favoritesPath, a.favorites)
	a.message = "deleted " + alias
	a.mode = modeList
	a.pendingDelete = ""
	if err := a.load(); err != nil {
		a.message = err.Error()
	}
}

func (a *app) connect() {
	host := a.selectedHost()
	if host == nil {
		return
	}
	a.recordConnection(host.Alias)
	a.connectTo = sshTarget(*host)
	a.closeTerminal()
}

func readEvent(r io.Reader) (any, error) {
	var buf [1]byte
	if _, err := r.Read(buf[:]); err != nil {
		return nil, err
	}
	return decodeEvent(buf[0], r)
}

// readEventTimeout waits up to timeout for a keystroke, polling instead of
// blocking so the caller can animate in between. Deliberately not a background
// goroutine: a reader parked on stdin would steal keystrokes from ssh once we
// hand the terminal over on connect.
func readEventTimeout(f *os.File, timeout time.Duration) (any, bool, error) {
	var buf [1]byte
	deadline := time.Now().Add(timeout)
	for {
		_ = syscallSetNonblock(f.Fd(), true)
		n, err := f.Read(buf[:])
		_ = syscallSetNonblock(f.Fd(), false)
		if n > 0 {
			// Decode against the real *os.File so escape sequences keep their
			// own non-blocking read path.
			event, err := decodeEvent(buf[0], f)
			return event, true, err
		}
		if err != nil && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EWOULDBLOCK) && !os.IsTimeout(err) {
			return nil, false, err
		}
		if !time.Now().Before(deadline) {
			return nil, false, nil
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func decodeEvent(b byte, r io.Reader) (any, error) {
	if b == 3 {
		return "ctrl-c", nil
	}
	if b == 13 || b == 10 {
		return "enter", nil
	}
	if b == 9 {
		return "tab", nil
	}
	if b == 127 || b == 8 {
		return "backspace", nil
	}
	if b != 0x1b {
		if b < utf8.RuneSelf {
			return rune(b), nil
		}
		more := make([]byte, utf8.UTFMax)
		more[0] = b
		n := 1
		for !utf8.FullRune(more[:n]) && n < len(more) {
			if _, err := r.Read(more[n : n+1]); err != nil {
				return nil, err
			}
			n++
		}
		ru, _ := utf8.DecodeRune(more[:n])
		return ru, nil
	}

	seq := readEscape(r)
	switch seq {
	case "":
		return "esc", nil
	case "[A":
		return "up", nil
	case "[B":
		return "down", nil
	case "[C":
		return "right", nil
	case "[D":
		return "left", nil
	case "[5~":
		return "pgup", nil
	case "[6~":
		return "pgdn", nil
	case "[Z":
		return "shift-tab", nil
	}
	if strings.HasPrefix(seq, "[<") && strings.HasSuffix(seq, "M") {
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(seq, "[<"), "M"), ";")
		if len(parts) == 3 {
			var x, y int
			fmt.Sscanf(parts[1], "%d", &x)
			fmt.Sscanf(parts[2], "%d", &y)
			return mouseEvent{x: x, y: y}, nil
		}
	}
	return seq, nil
}

func readEscape(r io.Reader) string {
	buf := make([]byte, 0, 16)
	tmp := make([]byte, 1)
	deadline := time.Now().Add(25 * time.Millisecond)
	for time.Now().Before(deadline) {
		if file, ok := r.(*os.File); ok {
			_ = syscallSetNonblock(file.Fd(), true)
			n, err := file.Read(tmp)
			_ = syscallSetNonblock(file.Fd(), false)
			if err != nil || n == 0 {
				time.Sleep(1 * time.Millisecond)
				continue
			}
		} else if _, err := r.Read(tmp); err != nil {
			break
		}
		buf = append(buf, tmp[0])
		if (tmp[0] >= 'A' && tmp[0] <= 'Z') || tmp[0] == '~' || tmp[0] == 'M' || tmp[0] == 'm' {
			break
		}
	}
	return string(buf)
}

func syscallSetNonblock(fd uintptr, nonblocking bool) error {
	return syscall.SetNonblock(int(fd), nonblocking)
}

// Frames are built in a buffer and flushed once. One syscall per redraw
// instead of one per writeAt, which is what keeps the animated theme from
// tearing.
var out = bufio.NewWriterSize(os.Stdout, 1<<16)

func flush() { _ = out.Flush() }

func clear() {
	out.WriteString("\x1b[2J\x1b[H")
}

// Occupancy records which cells the interface claimed this frame so the
// background layer can settle into the gaps instead of being punched full of
// holes. Claims are padded sideways by textMargin: a watermark that butts
// straight up against a letter reads as corruption rather than as depth.
const textMargin = 2

var (
	occW, occH int
	occupied   []bool
)

func resetOccupancy(width, height int) {
	if width != occW || height != occH {
		occW, occH, occupied = width, height, make([]bool, width*height)
		return
	}
	for i := range occupied {
		occupied[i] = false
	}
}

func cellFree(x, y int) bool {
	if x < 1 || x > occW || y < 1 || y > occH {
		return false
	}
	return !occupied[(y-1)*occW+(x-1)]
}

// writeAtRaw emits without claiming cells. The background layer uses it: if it
// marked occupancy, each glyph would block its own neighbours and the logo
// would come out as a dotted lattice instead of a shape.
func writeAtRaw(x, y int, text string) {
	fmt.Fprintf(out, "\x1b[%d;%dH%s", y, x, text)
}

func writeAt(x, y int, text string) {
	writeAtRaw(x, y, text)
	if y < 1 || y > occH {
		return
	}
	for i, n := -textMargin, visibleLen(text)+textMargin; i < n; i++ {
		if cx := x + i; cx >= 1 && cx <= occW {
			occupied[(y-1)*occW+(cx-1)] = true
		}
	}
}

// Theme system constants and globals
const (
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	italic = "\x1b[3m"
)

type Theme struct {
	Name    string
	Blue    string
	Purple  string
	Lavend  string
	Cyan    string
	Green   string
	Yellow  string
	Red     string
	Fg      string
	Comment string
	Shadow  string
	Gray    string
	BgSel   string
	BgBar   string
	BgKey   string
	BgCmd   string
	BgPurp  string
}

var Themes = []Theme{
	{
		// Dark Knight: black and grey do the work; yellow is an accent, not a
		// wash. The emblem is a small yellow mark on a black suit, so yellow is
		// rationed to the brand, pins and key caps — everything structural stays
		// neutral, which is what lets the yellow read at all.
		Name:    "Dark Knight",
		Blue:    "\x1b[38;2;126;132;140m", // neutral steel: frames, headers, rules
		Purple:  "\x1b[38;2;160;154;171m", // grey-violet: tags
		Lavend:  "\x1b[38;2;184;190;198m",
		Cyan:    "\x1b[38;2;191;197;204m", // lifted grey: the active channel
		Green:   "\x1b[38;2;111;168;111m", // nominal
		Yellow:  "\x1b[38;2;255;212;0m",   // bat yellow: brand, pins, key caps
		Red:     "\x1b[38;2;217;83;79m",   // alarm
		Fg:      "\x1b[38;2;232;232;232m", // neutral white
		Comment: "\x1b[38;2;138;143;150m",
		Shadow:  "\x1b[38;2;0;0;0m",    // true black
		Gray:    "\x1b[38;2;46;50;54m", // seams
		BgSel:   "\x1b[48;2;14;15;17m", // surfaces sit just off black so the
		BgBar:   "\x1b[48;2;8;9;10m",   // theme reads black; the terminal's own
		BgKey:   "\x1b[48;2;28;30;33m", // background still shows through
		BgCmd:   "\x1b[48;2;12;20;12m",
		BgPurp:  "\x1b[48;2;18;17;21m",
	},
	{
		Name:    "Nord",
		Blue:    "\x1b[38;2;136;192;208m",
		Purple:  "\x1b[38;2;180;142;173m",
		Lavend:  "\x1b[38;2;143;188;187m",
		Cyan:    "\x1b[38;2;129;161;193m",
		Green:   "\x1b[38;2;163;190;140m",
		Yellow:  "\x1b[38;2;235;203;139m",
		Red:     "\x1b[38;2;191;97;106m",
		Fg:      "\x1b[38;2;236;239;244m",
		Comment: "\x1b[38;2;216;222;233m",
		Shadow:  "\x1b[38;2;46;52;64m",
		Gray:    "\x1b[38;2;76;86;106m",
		BgSel:   "\x1b[48;2;67;76;94m",
		BgBar:   "\x1b[48;2;59;66;82m",
		BgKey:   "\x1b[48;2;76;86;106m",
		BgCmd:   "\x1b[48;2;46;61;50m",
		BgPurp:  "\x1b[48;2;61;46;61m",
	},
	{
		Name:    "Catppuccin Mocha",
		Blue:    "\x1b[38;2;137;180;250m",
		Purple:  "\x1b[38;2;203;166;247m",
		Lavend:  "\x1b[38;2;180;190;254m",
		Cyan:    "\x1b[38;2;148;226;213m",
		Green:   "\x1b[38;2;166;227;161m",
		Yellow:  "\x1b[38;2;249;226;175m",
		Red:     "\x1b[38;2;243;139;168m",
		Fg:      "\x1b[38;2;205;214;244m",
		Comment: "\x1b[38;2;166;173;200m",
		Shadow:  "\x1b[38;2;17;17;27m",
		Gray:    "\x1b[38;2;88;91;112m",
		BgSel:   "\x1b[48;2;49;50;68m",
		BgBar:   "\x1b[48;2;24;24;37m",
		BgKey:   "\x1b[48;2;69;71;90m",
		BgCmd:   "\x1b[48;2;30;46;35m",
		BgPurp:  "\x1b[48;2;46;30;46m",
	},
	{
		Name:    "Tokyo Night",
		Blue:    "\x1b[38;2;122;162;247m",
		Purple:  "\x1b[38;2;187;154;247m",
		Lavend:  "\x1b[38;2;157;180;252m",
		Cyan:    "\x1b[38;2;0;224;228m",
		Green:   "\x1b[38;2;158;206;106m",
		Yellow:  "\x1b[38;2;224;175;104m",
		Red:     "\x1b[38;2;247;118;142m",
		Fg:      "\x1b[38;2;192;202;245m",
		Comment: "\x1b[38;2;86;95;137m",
		Shadow:  "\x1b[38;2;22;22;30m",
		Gray:    "\x1b[38;2;56;74;104m",
		BgSel:   "\x1b[48;2;47;56;91m",
		BgBar:   "\x1b[48;2;26;27;38m",
		BgKey:   "\x1b[48;2;65;72;104m",
		BgCmd:   "\x1b[48;2;28;46;32m",
		BgPurp:  "\x1b[48;2;43;28;46m",
	},
	{
		Name:    "Dracula",
		Blue:    "\x1b[38;2;139;233;253m",
		Purple:  "\x1b[38;2;189;147;249m",
		Lavend:  "\x1b[38;2;255;121;198m",
		Cyan:    "\x1b[38;2;139;233;253m",
		Green:   "\x1b[38;2;80;250;123m",
		Yellow:  "\x1b[38;2;241;250;140m",
		Red:     "\x1b[38;2;255;85;85m",
		Fg:      "\x1b[38;2;248;248;242m",
		Comment: "\x1b[38;2;98;114;164m",
		Shadow:  "\x1b[38;2;24;25;37m",
		Gray:    "\x1b[38;2;68;71;90m",
		BgSel:   "\x1b[48;2;68;71;90m",
		BgBar:   "\x1b[48;2;40;42;54m",
		BgKey:   "\x1b[48;2;98;114;164m",
		BgCmd:   "\x1b[48;2;30;46;35m",
		BgPurp:  "\x1b[48;2;46;30;46m",
	},
	{
		Name:    "GitHub Dark",
		Blue:    "\x1b[38;2;88;166;255m",
		Purple:  "\x1b[38;2;188;121;247m",
		Lavend:  "\x1b[38;2;125;185;247m",
		Cyan:    "\x1b[38;2;56;189;186m",
		Green:   "\x1b[38;2;63;185;80m",
		Yellow:  "\x1b[38;2;210;153;34m",
		Red:     "\x1b[38;2;248;81;73m",
		Fg:      "\x1b[38;2;230;237;243m",
		Comment: "\x1b[38;2;139;148;158m",
		Shadow:  "\x1b[38;2;13;17;23m",
		Gray:    "\x1b[38;2;48;54;61m",
		BgSel:   "\x1b[48;2;13;33;57m",
		BgBar:   "\x1b[48;2;22;27;34m",
		BgKey:   "\x1b[48;2;33;38;45m",
		BgCmd:   "\x1b[48;2;20;38;24m",
		BgPurp:  "\x1b[48;2;38;20;38m",
	},
}

var (
	tnBlue    string
	tnPurple  string
	tnLavend  string
	tnCyan    string
	tnGreen   string
	tnYellow  string
	tnRed     string
	tnFg      string
	tnComment string
	tnShadow  string
	tnGray    string

	tnBgSel  string
	tnBgBar  string
	tnBgKey  string
	tnBgCmd  string
	tnBgPurp string
)

func defaultThemePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), ".termissh-theme")
}

func (a *app) applyTheme(idx int) {
	if idx < 0 || idx >= len(Themes) {
		idx = 0
	}
	a.activeTheme = idx
	t := Themes[idx]
	tnBlue = t.Blue
	tnPurple = t.Purple
	tnLavend = t.Lavend
	tnCyan = t.Cyan
	tnGreen = t.Green
	tnYellow = t.Yellow
	tnRed = t.Red
	tnFg = t.Fg
	tnComment = t.Comment
	tnShadow = t.Shadow
	tnGray = t.Gray
	tnBgSel = t.BgSel
	tnBgBar = t.BgBar
	tnBgKey = t.BgKey
	tnBgCmd = t.BgCmd
	tnBgPurp = t.BgPurp
}

func (a *app) loadTheme() error {
	data, err := os.ReadFile(a.themePath)
	if os.IsNotExist(err) {
		a.applyTheme(0) // Default to Nord
		return nil
	}
	if err != nil {
		a.applyTheme(0)
		return err
	}
	name := strings.TrimSpace(string(data))
	if name == "Batcave" {
		name = batTheme // renamed; keep anyone's saved choice working
	}
	for i, t := range Themes {
		if strings.EqualFold(t.Name, name) {
			a.applyTheme(i)
			return nil
		}
	}
	a.applyTheme(0)
	return nil
}

func (a *app) saveTheme() error {
	name := Themes[a.activeTheme].Name
	return atomicWrite(a.themePath, []byte(name))
}

func (a *app) cycleTheme() {
	next := (a.activeTheme + 1) % len(Themes)
	a.applyTheme(next)
	_ = a.saveTheme()
	a.message = fmt.Sprintf("Theme: %s (press 't' to cycle)", Themes[next].Name)
}

func style(text string, codes ...string) string {
	return strings.Join(codes, "") + text + reset
}

func drawBox(x, y, width, height int, title string) {
	if width < 4 || height < 3 {
		return
	}
	top := "╭" + strings.Repeat("─", width-2) + "╮"
	if title != "" && runeLen(title)+4 < width {
		top = "╭─" + title + strings.Repeat("─", width-runeLen(title)-3) + "╮"
	}
	writeAt(x, y, style(top, dim))
	for row := 1; row < height-1; row++ {
		writeAt(x, y+row, style("│", dim))
		writeAt(x+width-1, y+row, style("│", dim))
	}
	writeAt(x, y+height-1, style("╰"+strings.Repeat("─", width-2)+"╯", dim))
}

// gradientBar renders width copies of ch cycling through colors left-to-right.
func gradientBar(width int, colors []string, ch rune) string {
	if len(colors) == 0 || width <= 0 {
		return ""
	}
	n := len(colors)
	var b strings.Builder
	for i := 0; i < width; i++ {
		idx := (i * n) / max(width, 1)
		if idx >= n {
			idx = n - 1
		}
		b.WriteString(colors[idx])
		b.WriteRune(ch)
		b.WriteString(reset)
	}
	return b.String()
}

// gradientText colors each rune with sequential entries from colors.
func gradientText(text string, colors []string) string {
	if len(colors) == 0 {
		return text
	}
	runes := []rune(text)
	total := len(runes)
	if total == 0 {
		return ""
	}
	n := len(colors)
	var b strings.Builder
	for i, r := range runes {
		idx := (i * n) / total
		if idx >= n {
			idx = n - 1
		}
		b.WriteString(colors[idx])
		b.WriteString(bold)
		b.WriteRune(r)
		b.WriteString(reset)
	}
	return b.String()
}

// drawBoxWithShadow draws a box with a drop-shadow on the right and bottom edges.
func drawBoxWithShadow(x, y, width, height int, title string) {
	drawBox(x, y, width, height, title)
	sh := style("░", tnShadow)
	for dy := 1; dy <= height; dy++ {
		writeAt(x+width, y+dy, sh)
	}
	writeAt(x+1, y+height, style(strings.Repeat("░", width), tnShadow))
}

// drawBoxAccent draws a box with a colored accent border and drop-shadow.
func drawBoxAccent(x, y, width, height int, title, accentColor string) {
	if width < 4 || height < 3 {
		return
	}
	top := "╭" + strings.Repeat("─", width-2) + "╮"
	if title != "" && runeLen(title)+4 < width {
		top = "╭─" + title + strings.Repeat("─", width-runeLen(title)-3) + "╮"
	}
	writeAt(x, y, style(top, accentColor, bold))
	for row := 1; row < height-1; row++ {
		writeAt(x, y+row, style("│", accentColor))
		writeAt(x+width-1, y+row, style("│", accentColor))
	}
	writeAt(x, y+height-1, style("╰"+strings.Repeat("─", width-2)+"╯", accentColor, bold))
	sh := style("░", tnShadow)
	for dy := 1; dy <= height; dy++ {
		writeAt(x+width, y+dy, sh)
	}
	writeAt(x+1, y+height, style(strings.Repeat("░", width), tnShadow))
}

func searchPill(width int, value string, active bool) string {
	prefix := " / "
	content := prefix + value
	content = truncate(content, width)
	content = pad(content, width)
	if active {
		return style(content, tnBgSel, tnCyan, bold)
	}
	return style(content, tnBlue)
}

func metricLine(width int, label, value string) string {
	labelW := min(13, max(8, width/4))
	return style(pad(label, labelW), dim) + truncate(value, max(1, width-labelW))
}

func extraOptions(host HostEntry) []string {
	skip := map[string]bool{
		"hostname":     true,
		"user":         true,
		"port":         true,
		"identityfile": true,
	}
	keys := make([]string, 0, len(host.RawOptions))
	for key := range host.RawOptions {
		if !skip[strings.ToLower(key)] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	options := make([]string, 0, len(keys))
	for _, key := range keys {
		options = append(options, key+" "+host.RawOptions[key])
	}
	return options
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func chip(text string, color string) string {
	if color == dim {
		return style(" "+text+" ", dim)
	}
	bg := tnBgBar
	switch color {
	case tnBlue:
		bg = tnBgSel
	case tnLavend, tnYellow:
		bg = tnBgPurp
	}
	return style(" "+text+" ", color, bold, bg)
}

func actionBar(actions []string) string {
	parts := make([]string, 0, len(actions))
	for _, action := range actions {
		before, after, ok := strings.Cut(action, " ")
		if !ok {
			parts = append(parts, chip(action, dim))
			continue
		}
		parts = append(parts, style(" "+before+" ", tnYellow, bold, tnBgKey)+style(" "+after+" ", tnComment))
	}
	return strings.Join(parts, "  ")
}

func commandPreview(width int, command string) string {
	label := style(" $ ", tnGreen, bold, tnBgCmd)
	bodyWidth := max(1, width-visibleLen(label))
	return label + style(pad(truncate(command, bodyWidth), bodyWidth), tnGreen, bold)
}

func toast(message string, width int, danger bool) string {
	color := tnYellow
	if danger {
		color = tnRed
	}
	return style(pad(truncate(" ◈ "+message, width), width), color, bold, tnBgKey)
}

func fieldLabel(label string, active bool) string {
	if active {
		return style(pad(label, 13), bold, tnCyan)
	}
	return style(pad(label, 13), tnComment)
}

func inputField(width int, value string, active bool, empty bool, cursor int) string {
	if active {
		if empty {
			content := " " + pad(value, max(1, width-2)) + " "
			return style(content, tnBgSel, tnComment, italic)
		}
		runes := []rune(value)
		if cursor < 0 {
			cursor = 0
		}
		if cursor > len(runes) {
			cursor = len(runes)
		}
		cursorRunes := make([]rune, 0, len(runes)+1)
		cursorRunes = append(cursorRunes, runes[:cursor]...)
		cursorRunes = append(cursorRunes, '█')
		cursorRunes = append(cursorRunes, runes[cursor:]...)

		content := " " + pad(string(cursorRunes), max(1, width-2)) + " "
		return style(content, tnBgSel, tnCyan, bold)
	}

	content := " " + pad(value, max(1, width-2)) + " "
	if empty {
		return style(content, tnComment, italic)
	}
	return content
}

func fieldHint(label string) string {
	switch label {
	case "Alias":
		return "Name used by ssh, for example: prod-api"
	case "HostName":
		return "IP address or DNS name"
	case "User":
		return "Login user, optional when SSH default is enough"
	case "Port":
		return "Defaults to 22 when blank"
	case "IdentityFile":
		return "Private key path, optional"
	case "Jump Host":
		return "Connect via this host first — written as ProxyJump"
	case "Tags":
		return "Comma separated groups; search with #tag to filter"
	case "Extra Options":
		return "Semicolon separated Key=Value pairs, e.g. ForwardAgent=yes"
	}
	return ""
}

func visibleLen(s string) int {
	plainText := plain(s)
	return runeLen(plainText)
}

func plain(s string) string {
	var b strings.Builder
	inEscape := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inEscape {
			if c == 'm' {
				inEscape = false
			}
			continue
		}
		if c == 0x1b {
			inEscape = true
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func placeholder(label string) string {
	switch label {
	case "Alias":
		return "prod"
	case "HostName":
		return "203.0.113.10"
	case "User":
		return "ubuntu"
	case "Port":
		return "22"
	case "IdentityFile":
		return "~/.ssh/id_ed25519"
	case "Jump Host":
		return "bastion.company.com"
	case "Tags":
		return "work, db"
	case "Extra Options":
		return "ForwardAgent=yes; ServerAliveInterval=60"
	}
	return ""
}

func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if runeLen(s) <= width {
		return s
	}
	runes := []rune(s)
	if width == 1 {
		return "…"
	}
	return string(runes[:width-1]) + "…"
}

func pad(s string, width int) string {
	if runeLen(s) >= width {
		return truncate(s, width)
	}
	return s + strings.Repeat(" ", width-runeLen(s))
}

func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

func trimLastRune(s string) string {
	if s == "" {
		return s
	}
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}

func insertRuneAt(s string, r rune, idx int) (string, int) {
	runes := []rune(s)
	if idx < 0 {
		idx = 0
	}
	if idx > len(runes) {
		idx = len(runes)
	}
	newRunes := make([]rune, 0, len(runes)+1)
	newRunes = append(newRunes, runes[:idx]...)
	newRunes = append(newRunes, r)
	newRunes = append(newRunes, runes[idx:]...)
	return string(newRunes), idx + 1
}

func deleteRuneAt(s string, idx int) (string, int) {
	runes := []rune(s)
	if idx <= 0 || idx > len(runes) {
		return s, idx
	}
	newRunes := make([]rune, 0, len(runes)-1)
	newRunes = append(newRunes, runes[:idx-1]...)
	newRunes = append(newRunes, runes[idx:]...)
	return string(newRunes), idx - 1
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (a *app) promptSaveInTUI() bool {
	width, height := terminalSize()
	modalW := 54
	modalH := 7
	x := (width - modalW) / 2
	y := (height - modalH) / 2

	// Draw border and fill background to overlay opaque
	borderRight := strings.Repeat("─", modalW-16)
	writeAt(x, y, style("╭─ ", tnGreen, bold)+style("Confirm Save", tnGreen, bold)+style(" "+borderRight+"╮", tnGreen, bold))

	fill := strings.Repeat(" ", modalW-2)
	for r := 1; r < modalH-1; r++ {
		writeAt(x, y+r, style("│", tnGreen, bold)+fill+style("│", tnGreen, bold))
	}

	writeAt(x, y+modalH-1, style("╰"+strings.Repeat("─", modalW-2)+"╯", tnGreen, bold))

	// Message content
	msg := "Save changes to SSH configuration?"
	writeAt(x+(modalW-visibleLen(msg))/2, y+3, msg)

	// Buttons
	buttons := style("[y]", tnGreen, bold) + style(" Yes (save)", tnComment) + "   " + style("[n]", tnRed, bold) + style(" No (cancel)", tnComment)
	writeAt(x+(modalW-visibleLen(buttons))/2, y+5, buttons)

	// Drop shadow
	sh := style("░", tnShadow)
	for dy := 1; dy <= modalH; dy++ {
		writeAt(x+modalW, y+dy, sh)
	}
	writeAt(x+1, y+modalH, style(strings.Repeat("░", modalW), tnShadow))

	// Read one key
	for {
		flush()
		ev, err := readEvent(os.Stdin)
		if err != nil {
			return false
		}
		if r, ok := ev.(rune); ok {
			if r == 'y' || r == 'Y' {
				return true
			}
			if r == 'n' || r == 'N' {
				return false
			}
		}
		if s, ok := ev.(string); ok {
			if s == "esc" {
				return false
			}
		}
	}
}

func (a *app) checkConnection() {
	host := a.selectedHost()
	if host == nil {
		return
	}
	alias := host.Alias
	address := host.HostName
	if address == "" {
		address = host.Alias
	}
	port := host.Port
	if port == "" {
		port = "22"
	}
	target := net.JoinHostPort(address, port)

	a.message = fmt.Sprintf("Checking connection to %s (%s)...", alias, target)
	a.render()

	start := time.Now()
	conn, err := net.DialTimeout("tcp", target, 800*time.Millisecond)
	if err != nil {
		a.message = fmt.Sprintf("Host %s is offline (timeout)", alias)
	} else {
		conn.Close()
		duration := time.Since(start)
		a.message = fmt.Sprintf("Host %s is online (%dms)", alias, duration.Milliseconds())
	}
}
