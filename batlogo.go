package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// A bat silhouette spinning about its vertical axis. It is
// a flat plate in 3D: the orthographic projection of a Y-axis rotation is just
// x·cos(θ), and because a flat plate has a single surface normal, |cos(θ)| is
// also its shading — one number drives both the squash and the brightness. The
// plate flips through edge-on by itself when cos goes negative, which is what
// sells the rotation.
//
// The backdrop turns in every theme; the full-screen gold launch spin belongs
// to the Batman theme. The backdrop only fills cells the UI left free and keeps
// a margin from any text — a watermark that touches a letter reads as
// corruption rather than as depth.
const batTheme = "Dark Knight"

var batLogo = []string{
	"##                                               ##",
	"#####                                         #####",
	"########            ###     ###            ########",
	"###########         ###     ###         ###########",
	"##############     #############     ##############",
	"################# ############### #################",
	"###################################################",
	"###################################################",
	"###################################################",
	" ################################################# ",
	"  #####  #################################  #####  ",
	"   ###     ####  #################  ####     ###   ",
	"                  ###############                  ",
	"                    ###########                    ",
	"                       #####                       ",
}

// plateShades run from face-on to edge-on.
var plateShades = []string{"█", "▓", "▒", "░"}

// The backdrop turns slowly — roughly twelve seconds a revolution. A logo that
// spins at intro speed behind a list you are trying to read is a distraction;
// at this pace it registers as movement only if you look for it.
const (
	backdropFrame = 100 * time.Millisecond
	backdropStep  = 0.052
)

// backdropInk keeps the active theme's seam hue but pitches it to a fixed, low
// luminance. Scaling by a flat percentage instead would inherit each theme's
// own brightness — which left the backdrop invisible under themes whose seams
// are already dark, and heavier than intended under the brighter ones.
const backdropLuma = 58.0

func backdropInk() string {
	r, g, b, ok := parseRGB(tnGray)
	if !ok {
		return tnGray
	}
	luma := 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)
	if luma < 1 {
		return tnGray
	}
	scale := backdropLuma / luma
	lift := func(v int) int {
		return min(255, max(0, int(float64(v)*scale+0.5)))
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", lift(r), lift(g), lift(b))
}

func parseRGB(sgr string) (int, int, int, bool) {
	body, ok := strings.CutPrefix(sgr, "\x1b[38;2;")
	if !ok {
		return 0, 0, 0, false
	}
	parts := strings.Split(strings.TrimSuffix(body, "m"), ";")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var rgb [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return 0, 0, 0, false
		}
		rgb[i] = v
	}
	return rgb[0], rgb[1], rgb[2], true
}

func (a *app) animated() bool {
	return a.mode == modeList || a.mode == modeSearch
}

// renderBackdrop fills the interface's empty cells with the rotating bat.
func (a *app) renderBackdrop(width, height int) {
	cos := math.Cos(a.phase)
	ink := backdropInk()
	// Two soft levels only. Solid blocks behind a host list read as damage.
	shade := "░"
	if math.Abs(cos) > 0.55 {
		shade = "▒"
	}

	logoW := float64(len(batLogo[0])) / 2
	top := height/2 - len(batLogo)/2
	for row, line := range batLogo {
		y := top + row
		for col, ch := range line {
			if ch != '#' {
				continue
			}
			x := width/2 + int(math.Round((float64(col)-logoW)*cos))
			if !cellFree(x, y) {
				continue
			}
			writeAtRaw(x, y, style(shade, ink))
		}
	}
}

// drawBat renders the silhouette rotated to phase, centred at (cx, cy).
func drawBat(cx, cy int, phase float64, width, height int, color string) {
	cos := math.Cos(phase)
	shade := plateShades[min(len(plateShades)-1, int((1-math.Abs(cos))*float64(len(plateShades))))]

	logoW := float64(len(batLogo[0])) / 2
	top := cy - len(batLogo)/2
	for row, line := range batLogo {
		y := top + row
		if y < 1 || y > height {
			continue
		}
		for col, ch := range line {
			if ch != '#' {
				continue
			}
			x := cx + int(math.Round((float64(col)-logoW)*cos))
			if x < 1 || x > width {
				continue
			}
			writeAtRaw(x, y, style(shade, color))
		}
	}
}

// playIntro spins the bat once on launch. Any key skips it.
func (a *app) playIntro() {
	if Themes[a.activeTheme].Name != batTheme {
		return
	}
	width, height := terminalSize()
	if width < 60 || height < 20 {
		return // no room to be dramatic about it
	}

	const frame = 38 * time.Millisecond
	phase := 0.0
	for phase < 2*math.Pi {
		clear()
		drawBat(width/2, height/2, phase, width, height, tnYellow)

		caption := "T E R M I S S H"
		writeAt((width-len(caption))/2, height/2+len(batLogo)/2+2, style(caption, tnFg, bold))
		hint := "any key to skip"
		writeAt((width-len(hint))/2, height-2, style(hint, tnGray))
		flush()

		if _, ok, err := readEventTimeout(os.Stdin, frame); ok || err != nil {
			break
		}
		phase += 0.24
	}
	clear()
	flush()
}
