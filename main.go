// Loadr lädt Videos und Musik mit yt-dlp herunter: Adresse eingeben, Qualität
// wählen, die Datei landet im Zielordner. Warteschlange, Fortschritt und
// Oberfläche sind in Go, das Herunterladen selbst macht yt-dlp.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Dschonas04/baukasten/sso"
	"github.com/Dschonas04/baukasten/web"
)

var version = "dev"

// Einstellung kommt aus der Umgebung.
type Einstellung struct {
	Adresse      string
	Ziel         string // fertige Dateien
	Stand        string // Aufträge, SSO, Zwischenablage
	Vorlage      string // Dateiname, Ausgabevorlage von yt-dlp
	Parallel     int
	YtDlp        string
	ZusatzArgs   []string
	PotAdresse   string // bgutil-Anbieter für YouTube-PO-Token, leer = aus
	Plugins      string // Ordner mit yt-dlp-Plugins (bgutil-Plugin)
	Aktualisiere bool   // yt-dlp beim Start und täglich erneuern
	// Jellyfin bekommt fertige Dateien gemeldet (leer = aus).
	JellyfinAdresse    string
	JellyfinSchluessel string
	JellyfinPfad       string
}

func einstellungLesen() (Einstellung, error) {
	e := Einstellung{
		Adresse:      web.Umgebung("LOADR_ADRESSE", ":8081"),
		Ziel:         web.Umgebung("LOADR_ZIEL", "/downloads"),
		Stand:        web.Umgebung("LOADR_STAND", "/state"),
		Vorlage:      web.Umgebung("LOADR_VORLAGE", "%(title)s.%(ext)s"),
		YtDlp:        web.Umgebung("LOADR_YTDLP", "yt-dlp"),
		PotAdresse:   web.Umgebung("LOADR_POT_ADRESSE", ""),
		Plugins:      web.Umgebung("LOADR_PLUGINS", "/opt/yt-dlp-plugins"),
		Aktualisiere: web.Umgebung("LOADR_AKTUALISIEREN", "ja") == "ja",

		JellyfinAdresse:    web.Umgebung("LOADR_JELLYFIN_ADRESSE", ""),
		JellyfinSchluessel: web.Umgebung("LOADR_JELLYFIN_SCHLUESSEL", ""),
		JellyfinPfad:       web.Umgebung("LOADR_JELLYFIN_PFAD", ""),
	}
	p, err := strconv.Atoi(web.Umgebung("LOADR_PARALLEL", "2"))
	if err != nil || p < 1 || p > 16 {
		return e, errors.New("LOADR_PARALLEL muss zwischen 1 und 16 liegen")
	}
	e.Parallel = p
	zusatz := web.Umgebung("LOADR_YTDLP_ARGS", `["--embed-thumbnail","--convert-thumbnails","jpg","--embed-metadata"]`)
	if err := json.Unmarshal([]byte(zusatz), &e.ZusatzArgs); err != nil {
		return e, errors.New("LOADR_YTDLP_ARGS muss eine JSON-Liste sein, etwa [\"--embed-metadata\"]")
	}
	for _, ordner := range []string{e.Ziel, e.Stand, filepath.Join(e.Stand, "tmp")} {
		if err := os.MkdirAll(ordner, 0o755); err != nil {
			return e, err
		}
	}
	return e, nil
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("loadr: ")
	if len(os.Args) > 1 && os.Args[1] == "gesund" {
		os.Exit(gesundPruefen())
	}

	e, err := einstellungLesen()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	y := NeuesYtDlp(e)
	s, err := NeueSchlange(e, y)
	if err != nil {
		log.Fatal(err)
	}
	go s.Arbeiten(ctx)
	if e.Aktualisiere {
		go y.Pflegen(ctx)
	} else {
		go y.VersionLesen(ctx)
	}

	anmeldung := sso.NeuesSSO("Loadr", filepath.Join(e.Stand, "sso.json"), "LOADR_SSO_AUS")
	// Zustandsprüfung (Docker, Homarr) und Zeichen gehen auch ohne Anmeldung.
	anmeldung.Frei = []string{"/gesund", "/statisch/zeichen.svg"}
	b := NeueBilder(e.Stand)
	s.Vergessen = func(id string) { b.Vergessen("a-" + id) }
	if j := NeuesJellyfin(e.JellyfinAdresse, e.JellyfinSchluessel, e.JellyfinPfad); j != nil {
		s.Erledigt = func(a Auftrag) {
			go func() {
				melden, fertig := context.WithTimeout(ctx, 30*time.Second)
				defer fertig()
				if err := j.Melden(melden, a.Dateien); err != nil {
					log.Printf("Jellyfin für %s: %v", a.ID, err)
				}
			}()
		}
		log.Printf("meldet fertige Dateien an %s", e.JellyfinAdresse)
	}
	d := &Dienst{e: e, s: s, y: y, sso: anmeldung, b: b}
	srv := &http.Server{
		Addr:              e.Adresse,
		Handler:           d.Wege(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		aus, fertig := context.WithTimeout(context.Background(), 10*time.Second)
		defer fertig()
		_ = srv.Shutdown(aus)
	}()
	log.Printf("Version %s, lauscht auf %s, Ziel %s, %d parallel", version, e.Adresse, e.Ziel, e.Parallel)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	s.Beenden()
}

// gesundPruefen ist für den HEALTHCHECK im Image, ohne curl.
func gesundPruefen() int {
	adresse := web.Umgebung("LOADR_ADRESSE", ":8081")
	if strings.HasPrefix(adresse, ":") {
		adresse = "127.0.0.1" + adresse
	}
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + adresse + "/gesund")
	if err != nil {
		return 1
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
