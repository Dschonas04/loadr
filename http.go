package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
)

//go:embed web
var webDateien embed.FS

// Dienst verbindet Schlange, yt-dlp und Anmeldung mit HTTP.
type Dienst struct {
	e   Einstellung
	s   *Schlange
	y   *YtDlp
	sso *SSO
	b   *Bilder
	v   Vorschauen

	vorlagen map[string]*template.Template
}

func (d *Dienst) Wege() http.Handler {
	d.vorlagenLaden()
	m := http.NewServeMux()
	d.sso.Wege(m, nil)

	statisch, _ := fs.Sub(webDateien, "web/statisch")
	m.Handle("GET /statisch/", http.StripPrefix("/statisch/", zwischenspeichern(http.FileServerFS(statisch))))
	m.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, statisch, "zeichen.svg")
	})
	m.HandleFunc("GET /gesund", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })

	m.HandleFunc("GET /{$}", d.seite("laden"))
	m.HandleFunc("GET /dateien", d.seite("dateien"))
	m.HandleFunc("GET /einstellungen", d.seite("einstellungen"))

	m.HandleFunc("GET /api/auftraege", d.auftraege)
	m.HandleFunc("POST /api/auftraege", d.anlegen)
	m.HandleFunc("POST /api/auftraege/{id}/abbrechen", d.mitID(d.s.Abbrechen))
	m.HandleFunc("POST /api/auftraege/{id}/wiederholen", d.mitID(d.s.Wiederholen))
	m.HandleFunc("DELETE /api/auftraege/{id}", d.mitID(d.s.Entfernen))
	m.HandleFunc("POST /api/aufraeumen", d.aufraeumen)
	m.HandleFunc("POST /api/wiederholen", func(w http.ResponseWriter, r *http.Request) {
		antworten(w, http.StatusOK, map[string]int{"neu": d.s.AlleWiederholen()})
	})
	m.HandleFunc("POST /api/vorschau", d.vorschau)
	m.HandleFunc("GET /api/uebersicht", d.uebersicht)
	m.HandleFunc("GET /bild/v/{k}", d.bildVorschau)
	m.HandleFunc("GET /bild/a/{id}", d.bildAuftrag)
	m.HandleFunc("GET /bild/d/{name...}", d.bildDatei)
	m.HandleFunc("GET /api/ereignisse", d.ereignisse)

	m.HandleFunc("GET /api/dateien", d.dateienListe)
	m.HandleFunc("DELETE /api/dateien/{name...}", d.dateiLoeschen)
	m.HandleFunc("GET /holen/{name...}", d.dateiHolen)

	m.HandleFunc("GET /api/ytdlp", func(w http.ResponseWriter, r *http.Request) { antworten(w, http.StatusOK, d.y.Stand()) })
	m.HandleFunc("POST /api/ytdlp/aktualisieren", func(w http.ResponseWriter, r *http.Request) {
		if err := d.y.Aktualisieren(r.Context()); err != nil {
			fehler(w, http.StatusBadGateway, err.Error())
			return
		}
		antworten(w, http.StatusOK, d.y.Stand())
	})

	return protokoll(sicherheitsKoepfe(gleicheHerkunft(d.sso.Schutz(m))))
}

// ---------- Rahmen ----------

func protokoll(n http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		anfang := time.Now()
		n.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/ereignisse" && r.Method != http.MethodGet {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(anfang).Round(time.Millisecond))
		}
	})
}

func sicherheitsKoepfe(n http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; media-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		n.ServeHTTP(w, r)
	})
}

// gleicheHerkunft lässt ändernde Anfragen nur von der eigenen Seite zu.
// Der Kopf X-Loadr erzwingt bei fremden Seiten eine CORS-Vorabfrage, die nie erlaubt wird.
func gleicheHerkunft(n http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aendernd := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		if aendernd && strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/sso/") {
			if r.Header.Get("X-Loadr") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				fehler(w, http.StatusForbidden, "Anfrage nicht von Loadr selbst")
				return
			}
		}
		n.ServeHTTP(w, r)
	})
}

func zwischenspeichern(n http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		n.ServeHTTP(w, r)
	})
}

func antworten(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fehler(w http.ResponseWriter, code int, text string) {
	antworten(w, code, map[string]string{"fehler": text})
}

// ---------- Seiten ----------

type seitenDaten struct {
	App, Titel, Seite string
	Nutzer            SSONutzer
	Geschuetzt        bool
	Version           string
	E                 Einstellung
	Hinweis, Fehler   string
}

func kuerzel(name string) string {
	var out []rune
	for _, teil := range strings.Fields(name) {
		for _, r := range teil {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

func (d *Dienst) vorlagenLaden() {
	funktionen := template.FuncMap{"kuerzel": kuerzel}
	rahmen, err := fs.ReadFile(webDateien, "web/vorlagen/rahmen.html")
	if err != nil {
		log.Fatal(err)
	}
	d.vorlagen = map[string]*template.Template{}
	for _, name := range []string{"laden", "dateien", "einstellungen"} {
		t := template.Must(template.New("rahmen").Funcs(funktionen).Parse(strings.ReplaceAll(string(rahmen), "__START__", "/")))
		template.Must(t.ParseFS(webDateien, "web/vorlagen/nav.html", "web/vorlagen/"+name+".html"))
		d.vorlagen[name] = t
	}
}

var seitenTitel = map[string]string{"laden": "Herunterladen", "dateien": "Dateien", "einstellungen": "Einstellungen"}

func (d *Dienst) seite(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n, _ := d.sso.Wer(r)
		daten := seitenDaten{App: "Loadr", Titel: seitenTitel[name], Seite: name, Nutzer: n,
			Geschuetzt: d.sso.Geschuetzt(), Version: version, E: d.e}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := d.vorlagen[name].ExecuteTemplate(w, "rahmen", daten); err != nil {
			log.Printf("Seite %s: %v", name, err)
		}
	}
}

// ---------- Aufträge ----------

func (d *Dienst) auftraege(w http.ResponseWriter, r *http.Request) {
	antworten(w, http.StatusOK, d.s.Liste())
}

type anlegenAnfrage struct {
	URL       string   `json:"url"`
	URLs      []string `json:"urls"`
	Qualitaet string   `json:"qualitaet"`
	Format    string   `json:"format"`
	Optionen
}

func (d *Dienst) anlegen(w http.ResponseWriter, r *http.Request) {
	var a anlegenAnfrage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&a); err != nil {
		fehler(w, http.StatusBadRequest, "Anfrage nicht lesbar")
		return
	}
	adressen := a.URLs
	for _, z := range strings.FieldsFunc(a.URL, func(r rune) bool { return r == '\n' || r == ' ' || r == '\t' || r == '\r' }) {
		adressen = append(adressen, z)
	}
	if a.Qualitaet == "" {
		a.Qualitaet = "beste"
	}
	if a.Format == "" {
		a.Format = "mp4"
	}
	n, _ := d.sso.Wer(r)
	neu, err := d.s.Anlegen(adressen, a.Qualitaet, a.Format, or(n.Nutzer, n.Name), a.Optionen)
	if err != nil {
		fehler(w, http.StatusBadRequest, err.Error())
		return
	}
	antworten(w, http.StatusCreated, neu)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (d *Dienst) mitID(tun func(string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := tun(r.PathValue("id"))
		switch {
		case errors.Is(err, ErrUnbekannt):
			fehler(w, http.StatusNotFound, err.Error())
		case err != nil:
			fehler(w, http.StatusConflict, err.Error())
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func (d *Dienst) aufraeumen(w http.ResponseWriter, r *http.Request) {
	n := d.s.Aufraeumen(r.URL.Query().Get("alle") != "1")
	antworten(w, http.StatusOK, map[string]int{"entfernt": n})
}

// ereignisse schickt den Stand der Schlange per Server-Sent Events, höchstens
// zweimal je Sekunde.
func (d *Dienst) ereignisse(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	c, ab := d.s.Abonnieren()
	defer ab()
	senden := func() bool {
		roh, _ := json.Marshal(d.s.Liste())
		if _, err := fmt.Fprintf(w, "event: auftraege\ndata: %s\n\n", roh); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !senden() {
		return
	}
	puls := time.NewTicker(25 * time.Second)
	defer puls.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-puls.C:
			if _, err := fmt.Fprint(w, ": puls\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case <-c:
			time.Sleep(400 * time.Millisecond)
			if !senden() {
				return
			}
		}
	}
}

// ---------- Dateien ----------

type DateiEintrag struct {
	Name      string    `json:"name"`
	Groesse   int64     `json:"groesse"`
	Geaendert time.Time `json:"geaendert"`
	Art       string    `json:"art"` // video, audio, bild, sonst
}

func dateiArt(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".webm", ".mkv", ".mov", ".m4v":
		return "video"
	case ".mp3", ".m4a", ".opus", ".ogg", ".flac", ".wav", ".aac":
		return "audio"
	case ".jpg", ".jpeg", ".png", ".webp":
		return "bild"
	}
	return "sonst"
}

// sichererName lässt nur Namen innerhalb des Zielordners zu.
func sichererName(name string) (string, bool) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", false
	}
	sauber := path.Clean("/" + name)[1:]
	if sauber == "" || sauber == "." || !fs.ValidPath(sauber) {
		return "", false
	}
	return sauber, true
}

func (d *Dienst) dateienListe(w http.ResponseWriter, r *http.Request) {
	wurzel, err := os.OpenRoot(d.e.Ziel)
	if err != nil {
		fehler(w, http.StatusInternalServerError, "Zielordner nicht lesbar")
		return
	}
	defer wurzel.Close()
	liste := []DateiEintrag{}
	err = fs.WalkDir(wurzel.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if p != "." && strings.HasPrefix(e.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(e.Name(), ".") || strings.HasSuffix(e.Name(), ".part") {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return nil
		}
		liste = append(liste, DateiEintrag{Name: p, Groesse: info.Size(), Geaendert: info.ModTime().UTC(), Art: dateiArt(p)})
		return nil
	})
	if err != nil {
		fehler(w, http.StatusInternalServerError, err.Error())
		return
	}
	slices.SortFunc(liste, func(a, b DateiEintrag) int { return b.Geaendert.Compare(a.Geaendert) })
	antworten(w, http.StatusOK, liste)
}

func (d *Dienst) dateiHolen(w http.ResponseWriter, r *http.Request) {
	name, ok := sichererName(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	wurzel, err := os.OpenRoot(d.e.Ziel)
	if err != nil {
		http.Error(w, "Zielordner nicht lesbar", http.StatusInternalServerError)
		return
	}
	defer wurzel.Close()
	f, err := wurzel.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	art := "attachment"
	if r.URL.Query().Get("anzeigen") == "1" && dateiArt(name) != "sonst" {
		art = "inline"
	}
	w.Header().Set("Content-Disposition", art+"; filename*=UTF-8''"+urlEscape(path.Base(name)))
	http.ServeContent(w, r, path.Base(name), info.ModTime(), f)
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (d *Dienst) dateiLoeschen(w http.ResponseWriter, r *http.Request) {
	name, ok := sichererName(r.PathValue("name"))
	if !ok {
		fehler(w, http.StatusBadRequest, "ungültiger Name")
		return
	}
	wurzel, err := os.OpenRoot(d.e.Ziel)
	if err != nil {
		fehler(w, http.StatusInternalServerError, "Zielordner nicht lesbar")
		return
	}
	defer wurzel.Close()
	info, err := wurzel.Lstat(name)
	if err != nil || info.IsDir() {
		fehler(w, http.StatusNotFound, "Datei nicht gefunden")
		return
	}
	if err := wurzel.Remove(name); err != nil {
		fehler(w, http.StatusInternalServerError, "Löschen gescheitert: "+err.Error())
		return
	}
	log.Printf("Datei gelöscht: %s", name)
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Vorschau, Bilder, Übersicht ----------

func (d *Dienst) vorschau(w http.ResponseWriter, r *http.Request) {
	var a struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&a); err != nil {
		fehler(w, http.StatusBadRequest, "Anfrage nicht lesbar")
		return
	}
	info, err := d.y.Ansehen(r.Context(), a.URL)
	if err != nil {
		fehler(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	v := vorschauAus(info)
	quelle := info.bestesBild()
	if quelle == "" && len(info.Entries) > 0 {
		quelle = info.Entries[0].bestesBild()
	}
	if k := d.v.merken(quelle); k != "" {
		v.Schluessel = k
		v.Bild = "/bild/v/" + k
	}
	antworten(w, http.StatusOK, v)
}

func bildSenden(w http.ResponseWriter, r *http.Request, p string, ok bool) {
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, p)
}

func (d *Dienst) bildVorschau(w http.ResponseWriter, r *http.Request) {
	k := r.PathValue("k")
	quelle := d.v.quelle(k)
	if quelle == "" {
		http.NotFound(w, r)
		return
	}
	p, ok := d.b.Holen("v-"+k, ausNetz(quelle))
	bildSenden(w, r, p, ok)
}

func (d *Dienst) bildAuftrag(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var quelle string
	for _, a := range d.s.Liste() {
		if a.ID == id {
			quelle = a.Bildquelle
			break
		}
	}
	if quelle == "" {
		http.NotFound(w, r)
		return
	}
	p, ok := d.b.Holen("a-"+id, ausNetz(quelle))
	bildSenden(w, r, p, ok)
}

// bildDatei zeigt das eingebettete Titelbild einer heruntergeladenen Datei.
func (d *Dienst) bildDatei(w http.ResponseWriter, r *http.Request) {
	name, ok := sichererName(r.PathValue("name"))
	if !ok || (dateiArt(name) != "video" && dateiArt(name) != "audio") {
		http.NotFound(w, r)
		return
	}
	wurzel, err := os.OpenRoot(d.e.Ziel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := wurzel.Stat(name)
	_ = wurzel.Close()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	// Pfad erst nach der Prüfung über os.Root zusammensetzen; Symlinks nach draußen fallen dort auf.
	summe := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d", name, info.Size(), info.ModTime().UnixNano()))
	p, ok := d.b.Holen("d-"+hex.EncodeToString(summe[:16]), ausDatei(r.Context(), filepath.Join(d.e.Ziel, filepath.FromSlash(name))))
	bildSenden(w, r, p, ok)
}

type Uebersicht struct {
	Frei   uint64   `json:"frei"`
	Gesamt uint64   `json:"gesamt"`
	Ordner []string `json:"ordner"`
}

func (d *Dienst) uebersicht(w http.ResponseWriter, r *http.Request) {
	u := Uebersicht{Ordner: []string{}}
	var st syscall.Statfs_t
	if err := syscall.Statfs(d.e.Ziel, &st); err == nil {
		u.Frei = st.Bavail * uint64(st.Bsize)
		u.Gesamt = st.Blocks * uint64(st.Bsize)
	}
	if wurzel, err := os.OpenRoot(d.e.Ziel); err == nil {
		_ = fs.WalkDir(wurzel.FS(), ".", func(p string, e fs.DirEntry, err error) error {
			if err != nil || !e.IsDir() || p == "." {
				return nil
			}
			if strings.HasPrefix(e.Name(), ".") || strings.Count(p, "/") >= 2 {
				return fs.SkipDir
			}
			u.Ordner = append(u.Ordner, p)
			return nil
		})
		_ = wurzel.Close()
	}
	antworten(w, http.StatusOK, u)
}
