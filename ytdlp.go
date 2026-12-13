package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// YtDlp ruft das Programm yt-dlp auf und hält es aktuell.
type YtDlp struct {
	e Einstellung

	mu           sync.RWMutex
	version      string
	geprueft     time.Time
	pflegeFehler string
	pflegeLauf   sync.Mutex
}

func NeuesYtDlp(e Einstellung) *YtDlp { return &YtDlp{e: e} }

// Stand für die Einstellungsseite.
type YtDlpStand struct {
	Version  string    `json:"version"`
	Geprueft time.Time `json:"geprueft,omitzero"`
	Fehler   string    `json:"fehler,omitempty"`
}

func (y *YtDlp) Stand() YtDlpStand {
	y.mu.RLock()
	defer y.mu.RUnlock()
	return YtDlpStand{Version: y.version, Geprueft: y.geprueft, Fehler: y.pflegeFehler}
}

func (y *YtDlp) befehl(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, y.e.YtDlp, args...)
	c.Env = append(os.Environ(), "HOME="+y.e.Stand)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Abbruch trifft die ganze Prozessgruppe, also auch ffmpeg.
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
	c.WaitDelay = 15 * time.Second
	return c
}

func (y *YtDlp) VersionLesen(ctx context.Context) {
	lauf, fertig := context.WithTimeout(ctx, 30*time.Second)
	defer fertig()
	out, err := y.befehl(lauf, "--version").Output()
	y.mu.Lock()
	defer y.mu.Unlock()
	if err != nil {
		y.version, y.pflegeFehler = "", "yt-dlp nicht startbar: "+err.Error()
		return
	}
	y.version = strings.TrimSpace(string(out))
}

// Aktualisieren lässt yt-dlp sich selbst erneuern (nur die eigenständige Ausgabe kann das).
func (y *YtDlp) Aktualisieren(ctx context.Context) error {
	if !y.pflegeLauf.TryLock() {
		return errors.New("Aktualisierung läuft schon")
	}
	defer y.pflegeLauf.Unlock()
	lauf, fertig := context.WithTimeout(ctx, 3*time.Minute)
	defer fertig()
	out, err := y.befehl(lauf, "-U").CombinedOutput()
	letzte := letzteZeile(string(out))
	y.mu.Lock()
	y.geprueft = time.Now().UTC()
	if err != nil {
		y.pflegeFehler = "Aktualisierung gescheitert: " + letzte
	} else {
		y.pflegeFehler = ""
	}
	y.mu.Unlock()
	y.VersionLesen(ctx)
	if err != nil {
		return errors.New(y.Stand().Fehler)
	}
	log.Printf("yt-dlp: %s", letzte)
	return nil
}

// Pflegen erneuert yt-dlp beim Start und dann täglich; YouTube & Co. ändern sich oft.
func (y *YtDlp) Pflegen(ctx context.Context) {
	for {
		if err := y.Aktualisieren(ctx); err != nil {
			log.Printf("yt-dlp: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

func letzteZeile(s string) string {
	z := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(z[len(z)-1])
}

// formatArgs übersetzt Qualität und Format in Schalter für yt-dlp.
func formatArgs(qualitaet, format string) []string {
	switch format {
	case "m4a", "mp3", "opus":
		args := []string{"-f", "ba/b", "-x", "--audio-format", format}
		if format == "mp3" {
			args = append(args, "--audio-quality", "0")
		}
		return args
	}
	args := []string{"-f", "bv*+ba/b"}
	var sortierung []string
	if qualitaet != "beste" {
		sortierung = append(sortierung, "res:"+qualitaet)
	}
	if format == "mp4" {
		sortierung = append(sortierung, "ext:mp4:m4a")
		args = append(args, "--merge-output-format", "mp4", "--remux-video", "mp4")
	}
	if len(sortierung) > 0 {
		args = append(args, "-S", strings.Join(sortierung, ","))
	}
	return args
}

const (
	zeichenFortschritt = "LOADR_FORTSCHRITT|"
	zeichenTitel       = "LOADR_TITEL|"
	zeichenDatei       = "LOADR_DATEI|"
)

func (y *YtDlp) ladeArgs(a Auftrag) []string {
	args := []string{
		"--newline", "--progress", "--no-simulate", "--color", "never", "--no-mtime",
		"--trim-filenames", "200",
		"--cache-dir", filepath.Join(y.e.Stand, "cache"),
		"-P", "home:" + filepath.Join(y.e.Ziel, a.Ordner), "-P", "temp:" + y.Zwischenordner(a.ID),
		"-o", y.e.Vorlage,
		"--progress-template", "download:" + zeichenFortschritt +
			"%(progress.status)s|%(progress.downloaded_bytes)s|%(progress.total_bytes)s|" +
			"%(progress.total_bytes_estimate)s|%(progress.speed)s|%(progress.eta)s|" +
			"%(info.playlist_index)s|%(info.n_entries)s",
		// Titel zuletzt: er darf | enthalten.
		"--print", "before_dl:" + zeichenTitel + "%(playlist_index)s|%(n_entries)s|%(duration)s|%(thumbnail)s|%(title)s",
		"--print", "after_move:" + zeichenDatei + "%(filepath)s",
	}
	args = append(args, y.potArgs()...)
	args = append(args, optionArgs(a)...)
	args = append(args, formatArgs(a.Qualitaet, a.Format)...)
	args = append(args, y.e.ZusatzArgs...)
	return append(args, "--", a.URL)
}

func (y *YtDlp) potArgs() []string {
	if y.e.PotAdresse == "" {
		return nil
	}
	args := []string{"--extractor-args", "youtubepot-bgutilhttp:base_url=" + y.e.PotAdresse}
	if info, err := os.Stat(y.e.Plugins); err == nil && info.IsDir() {
		args = append(args, "--plugin-dirs", y.e.Plugins)
	}
	return args
}

func istAudio(format string) bool { return format == "m4a" || format == "mp3" || format == "opus" }

// optionArgs übersetzt die Zusatzwünsche eines Auftrags.
func optionArgs(a Auftrag) []string {
	var args []string
	if a.NurEinzeln {
		args = append(args, "--no-playlist")
	} else {
		args = append(args, "--yes-playlist")
	}
	if a.Untertitel && !istAudio(a.Format) {
		args = append(args, "--write-subs", "--write-auto-subs", "--sub-langs", "de.*,en.*,-live_chat", "--embed-subs")
	}
	if a.Kapitel {
		args = append(args, "--embed-chapters")
	}
	if a.Werbung {
		args = append(args, "--sponsorblock-remove", "sponsor,selfpromo,interaction")
	}
	if a.Start != "" || a.Ende != "" {
		von, bis := a.Start, a.Ende
		if von == "" {
			von = "0"
		}
		if bis == "" {
			bis = "inf"
		}
		// Ohne genaue Schnitte beginnt der Ausschnitt am vorigen Schlüsselbild, oft Sekunden zu früh.
		args = append(args, "--download-sections", "*"+von+"-"+bis, "--force-keyframes-at-cuts")
	}
	return args
}

// Zwischenordner hält die Teildateien eines Auftrags bis zum Verschieben ins Ziel.
func (y *YtDlp) Zwischenordner(id string) string {
	return filepath.Join(y.e.Stand, "tmp", id)
}

// Meldung ist eine ausgewertete Zeile von yt-dlp.
type Meldung struct {
	Titel       string
	Bild        string
	Dauer       float64
	Datei       string
	Schritt     string
	Fortschritt bool
	Anteil      float64 // 0..1 der aktuellen Datei
	Tempo       float64
	Rest        int
	Groesse     int64
	Nummer      int
	Anzahl      int
}

func zahl(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return f
}

// auswerten liest eine Ausgabezeile; ok=false, wenn sie nichts Neues sagt.
func auswerten(zeile, ziel string) (Meldung, bool) {
	var m Meldung
	switch {
	case strings.HasPrefix(zeile, zeichenFortschritt):
		f := strings.Split(strings.TrimPrefix(zeile, zeichenFortschritt), "|")
		if len(f) < 8 {
			return m, false
		}
		gesamt := zahl(f[2])
		if gesamt == 0 {
			gesamt = zahl(f[3])
		}
		m.Fortschritt, m.Schritt = true, "herunterladen"
		if f[0] == "finished" {
			m.Anteil = 1
		} else if gesamt > 0 {
			m.Anteil = min(zahl(f[1])/gesamt, 1)
		}
		m.Groesse, m.Tempo, m.Rest = int64(gesamt), zahl(f[4]), int(zahl(f[5]))
		m.Nummer, m.Anzahl = int(zahl(f[6])), int(zahl(f[7]))
		return m, true
	case strings.HasPrefix(zeile, zeichenTitel):
		f := strings.SplitN(strings.TrimPrefix(zeile, zeichenTitel), "|", 5)
		if len(f) < 5 {
			return m, false
		}
		m.Nummer, m.Anzahl, m.Dauer = int(zahl(f[0])), int(zahl(f[1])), zahl(f[2])
		if strings.HasPrefix(f[3], "http") {
			m.Bild = f[3]
		}
		m.Titel = f[4]
		m.Schritt = "herunterladen"
		return m, true
	case strings.HasPrefix(zeile, zeichenDatei):
		p := strings.TrimPrefix(zeile, zeichenDatei)
		if rel, err := filepath.Rel(ziel, p); err == nil && !strings.HasPrefix(rel, "..") {
			p = rel
		}
		m.Datei = p
		return m, true
	case strings.HasPrefix(zeile, "[Merger]"), strings.HasPrefix(zeile, "[ExtractAudio]"),
		strings.HasPrefix(zeile, "[VideoRemuxer]"), strings.HasPrefix(zeile, "[EmbedThumbnail]"),
		strings.HasPrefix(zeile, "[Metadata]"), strings.HasPrefix(zeile, "[ThumbnailsConvertor]"):
		m.Schritt = "nachbearbeiten"
		return m, true
	}
	return m, false
}

// anwenden trägt die Meldung in den Auftrag ein (unter der Sperre der Schlange).
func (m Meldung) anwenden(a *Auftrag) {
	if m.Titel != "" && (a.Titel == "" || m.Anzahl <= 1) {
		a.Titel = m.Titel
	}
	if m.Anzahl > 1 && m.Titel != "" && a.Anzahl == 0 {
		a.Titel = fmt.Sprintf("Playlist: %s …", m.Titel)
	}
	if m.Anzahl > 0 {
		a.Nummer, a.Anzahl = m.Nummer, m.Anzahl
	}
	if m.Bild != "" && a.Bildquelle == "" {
		a.Bildquelle = m.Bild
	}
	if m.Dauer > 0 && m.Anzahl <= 1 {
		a.Dauer = m.Dauer
	}
	if m.Schritt != "" {
		a.Schritt = m.Schritt
	}
	if m.Fortschritt {
		a.Tempo, a.Rest, a.Groesse = m.Tempo, m.Rest, m.Groesse
		anteil := m.Anteil
		if a.Anzahl > 1 && a.Nummer > 0 {
			anteil = (float64(a.Nummer-1) + anteil) / float64(a.Anzahl)
		}
		a.Prozent = anteil * 100
	}
	if m.Datei != "" && !strings.Contains(strings.Join(a.Dateien, "\x00"), m.Datei) {
		a.Dateien = append(a.Dateien, m.Datei)
	}
}

// Laden führt yt-dlp für einen Auftrag aus und meldet jede Änderung.
func (y *YtDlp) Laden(ctx context.Context, a Auftrag, melden func(Meldung)) error {
	c := y.befehl(ctx, y.ladeArgs(a)...)
	aus, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	fehlerAus, err := c.StderrPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return fmt.Errorf("yt-dlp nicht startbar: %w", err)
	}

	var mu sync.Mutex
	var letzterFehler string
	var wg sync.WaitGroup
	lesen := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			z := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(z, "ERROR:") {
				mu.Lock()
				letzterFehler = strings.TrimSpace(strings.TrimPrefix(z, "ERROR:"))
				mu.Unlock()
				continue
			}
			if m, ok := auswerten(z, y.e.Ziel); ok {
				melden(m)
			}
		}
	}
	wg.Add(2)
	go lesen(aus)
	go lesen(fehlerAus)
	wg.Wait()
	err = c.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		mu.Lock()
		defer mu.Unlock()
		if letzterFehler != "" {
			return errors.New(letzterFehler)
		}
		return fmt.Errorf("yt-dlp beendet: %v", err)
	}
	return nil
}
