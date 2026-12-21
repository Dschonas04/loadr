package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Zustände eines Auftrags.
const (
	Wartet      = "wartet"
	Laeuft      = "laeuft"
	Fertig      = "fertig"
	Gescheitert = "fehler"
	Abgebrochen = "abgebrochen"
)

// Auftrag ist eine Adresse, die heruntergeladen wird. Eine Playlist ist ein
// Auftrag mit mehreren Dateien.
type Auftrag struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Qualitaet string    `json:"qualitaet"`
	Format    string    `json:"format"`
	Von       string    `json:"von,omitempty"`
	Angelegt  time.Time `json:"angelegt"`
	Optionen
	Beendet time.Time `json:"beendet,omitzero"`

	Status  string   `json:"status"`
	Titel   string   `json:"titel,omitempty"`
	Dateien []string `json:"dateien,omitempty"`
	Fehler  string   `json:"fehler,omitempty"`
	Dauer   float64  `json:"dauer,omitempty"` // Sekunden, nur bei einzelnen Videos

	// Bildquelle ist die Adresse des Vorschaubilds bei der Seite; ausgeliefert wird es über /bild/.
	Bildquelle string `json:"bildquelle,omitempty"`

	// Fortschritt, nur während des Laufs sinnvoll.
	Prozent   float64 `json:"prozent"`
	Tempo     float64 `json:"tempo,omitempty"` // Byte je Sekunde
	Rest      int     `json:"rest,omitempty"`  // Sekunden
	Groesse   int64   `json:"groesse,omitempty"`
	Nummer    int     `json:"nummer,omitempty"` // in der Playlist
	Anzahl    int     `json:"anzahl,omitempty"`
	Schritt   string  `json:"schritt,omitempty"` // herunterladen, nachbearbeiten
	abbruch   context.CancelFunc
	abbrechen bool
}

// neuEinstellen setzt den Auftrag auf Anfang, er wartet dann wieder.
func (a *Auftrag) neuEinstellen() {
	a.Status, a.Fehler, a.Schritt = Wartet, "", ""
	a.Prozent, a.Tempo, a.Rest = 0, 0, 0
	a.Beendet = time.Time{}
}

// offen heißt: wartet oder läuft.
func (a *Auftrag) offen() bool { return a.Status == Wartet || a.Status == Laeuft }

// Optionen sind Zusatzwünsche zu einem Auftrag.
type Optionen struct {
	Ordner     string `json:"ordner,omitempty"`     // Unterordner im Ziel
	NurEinzeln bool   `json:"nurEinzeln,omitempty"` // bei Video in Playlist nur das Video
	Untertitel bool   `json:"untertitel,omitempty"` // Deutsch und Englisch einbetten
	Kapitel    bool   `json:"kapitel,omitempty"`
	Werbung    bool   `json:"werbung,omitempty"` // SponsorBlock: Werbeteile herausschneiden
	Start      string `json:"start,omitempty"`   // Ausschnitt, etwa 1:30
	Ende       string `json:"ende,omitempty"`
}

var zeitMuster = regexp.MustCompile(`^(\d{1,2}:){0,2}\d{1,6}(\.\d{1,3})?$`)

// pruefen säubert die Optionen.
func (o *Optionen) pruefen() error {
	o.Ordner = strings.Trim(strings.TrimSpace(o.Ordner), "/")
	if strings.Contains(o.Ordner, "..") || strings.ContainsAny(o.Ordner, "\\:*?\"<>|") {
		return errors.New("ungültiger Ordnername")
	}
	if o.Ordner != "" {
		sauber, ok := sichererName(o.Ordner)
		if !ok || strings.HasPrefix(sauber, ".") || strings.Contains(sauber, "/.") || len(sauber) > 120 {
			return errors.New("ungültiger Ordnername")
		}
		o.Ordner = sauber
	}
	o.Start, o.Ende = strings.TrimSpace(o.Start), strings.TrimSpace(o.Ende)
	for _, z := range []string{o.Start, o.Ende} {
		if z != "" && !zeitMuster.MatchString(z) {
			return errors.New("Zeit bitte als 90, 1:30 oder 1:02:03")
		}
	}
	return nil
}

// Schlange hält alle Aufträge, arbeitet sie ab und meldet Änderungen.
type Schlange struct {
	e     Einstellung
	y     *YtDlp
	datei string

	mu       sync.Mutex
	liste    []*Auftrag
	wecker   chan struct{}
	laeufer  sync.WaitGroup
	hoerer   map[chan struct{}]struct{}
	sichernT *time.Timer

	// Vergessen räumt zu entfernten Aufträgen gehörende Dinge weg (Vorschaubild).
	Vergessen func(id string)
	// Erledigt läuft nach jedem fertigen Auftrag, mit einer Kopie davon.
	Erledigt func(a Auftrag)
}

func (s *Schlange) vergessen(ids ...string) {
	if s.Vergessen == nil {
		return
	}
	for _, id := range ids {
		s.Vergessen(id)
	}
}

var gueltigeFormate = []string{"mp4", "beliebig", "m4a", "mp3", "opus"}
var gueltigeQualitaeten = []string{"beste", "2160", "1440", "1080", "720", "480", "360"}

func NeueSchlange(e Einstellung, y *YtDlp) (*Schlange, error) {
	s := &Schlange{e: e, y: y, datei: filepath.Join(e.Stand, "auftraege.json"),
		wecker: make(chan struct{}, 1), hoerer: map[chan struct{}]struct{}{}}
	roh, err := os.ReadFile(s.datei)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(roh, &s.liste); err != nil {
			return nil, err
		}
	}
	// Was beim letzten Stopp lief, kommt wieder in die Schlange.
	for _, a := range s.liste {
		if a.Status == Laeuft {
			a.neuEinstellen()
		}
	}
	return s, nil
}

func neueID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// webAdresse lässt nur vollständige http- und https-Adressen zu.
func webAdresse(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("keine gültige Adresse: " + s)
	}
	return u.String(), nil
}

// Anlegen prüft die Angaben und stellt einen Auftrag je Adresse ein.
func (s *Schlange) Anlegen(adressen []string, qualitaet, format, von string, o Optionen) ([]*Auftrag, error) {
	if err := o.pruefen(); err != nil {
		return nil, err
	}
	if !slices.Contains(gueltigeFormate, format) {
		return nil, errors.New("unbekanntes Format")
	}
	if !slices.Contains(gueltigeQualitaeten, qualitaet) {
		return nil, errors.New("unbekannte Qualität")
	}
	var neu []*Auftrag
	for _, a := range adressen {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		adresse, err := webAdresse(a)
		if err != nil {
			return nil, err
		}
		neu = append(neu, &Auftrag{ID: neueID(), URL: adresse, Qualitaet: qualitaet, Format: format,
			Von: von, Angelegt: time.Now().UTC(), Status: Wartet, Optionen: o})
	}
	if len(neu) == 0 {
		return nil, errors.New("keine Adresse angegeben")
	}
	if len(neu) > 200 {
		return nil, errors.New("höchstens 200 Adressen auf einmal")
	}
	s.mu.Lock()
	s.liste = append(s.liste, neu...)
	s.mu.Unlock()
	s.geaendert(true)
	s.wecken()
	return neu, nil
}

func (s *Schlange) wecken() {
	select {
	case s.wecker <- struct{}{}:
	default:
	}
}

// Liste gibt eine Kopie aller Aufträge, neueste zuerst.
func (s *Schlange) Liste() []Auftrag {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Auftrag, 0, len(s.liste))
	for i := len(s.liste) - 1; i >= 0; i-- {
		a := *s.liste[i]
		a.Dateien = slices.Clone(a.Dateien)
		out = append(out, a)
	}
	return out
}

func (s *Schlange) finden(id string) *Auftrag {
	for _, a := range s.liste {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// Bildquelle gibt die Adresse des Vorschaubilds, leer bei unbekanntem Auftrag.
func (s *Schlange) Bildquelle(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.finden(id); a != nil {
		return a.Bildquelle
	}
	return ""
}

var ErrUnbekannt = errors.New("Auftrag nicht gefunden")

// Abbrechen stoppt einen laufenden oder wartenden Auftrag.
func (s *Schlange) Abbrechen(id string) error {
	s.mu.Lock()
	a := s.finden(id)
	if a == nil {
		s.mu.Unlock()
		return ErrUnbekannt
	}
	switch a.Status {
	case Wartet:
		a.Status, a.Beendet = Abgebrochen, time.Now().UTC()
	case Laeuft:
		a.abbrechen = true
		if a.abbruch != nil {
			a.abbruch()
		}
	}
	s.mu.Unlock()
	s.geaendert(true)
	return nil
}

// Wiederholen stellt einen beendeten Auftrag neu ein.
func (s *Schlange) Wiederholen(id string) error {
	s.mu.Lock()
	a := s.finden(id)
	if a == nil {
		s.mu.Unlock()
		return ErrUnbekannt
	}
	if a.offen() {
		s.mu.Unlock()
		return errors.New("Auftrag läuft noch")
	}
	a.neuEinstellen()
	s.mu.Unlock()
	s.geaendert(true)
	s.wecken()
	return nil
}

// AlleWiederholen stellt alle gescheiterten Aufträge neu ein.
func (s *Schlange) AlleWiederholen() int {
	s.mu.Lock()
	n := 0
	for _, a := range s.liste {
		if a.Status == Gescheitert {
			a.neuEinstellen()
			n++
		}
	}
	s.mu.Unlock()
	if n > 0 {
		s.geaendert(true)
		s.wecken()
	}
	return n
}

// Entfernen nimmt einen beendeten Auftrag aus der Liste. Die Dateien bleiben.
func (s *Schlange) Entfernen(id string) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.liste, func(a *Auftrag) bool { return a.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return ErrUnbekannt
	}
	if s.liste[i].offen() {
		s.mu.Unlock()
		return errors.New("erst abbrechen")
	}
	s.liste = slices.Delete(s.liste, i, i+1)
	s.mu.Unlock()
	s.vergessen(id)
	s.geaendert(true)
	return nil
}

// Aufraeumen entfernt alle beendeten Aufträge; nurFertige lässt Fehler stehen.
func (s *Schlange) Aufraeumen(nurFertige bool) int {
	s.mu.Lock()
	var weg []string
	s.liste = slices.DeleteFunc(s.liste, func(a *Auftrag) bool {
		raus := a.Status == Fertig || !nurFertige && !a.offen()
		if raus {
			weg = append(weg, a.ID)
		}
		return raus
	})
	s.mu.Unlock()
	s.vergessen(weg...)
	if len(weg) > 0 {
		s.geaendert(true)
	}
	return len(weg)
}

// Arbeiten startet wartende Aufträge, bis zu Parallel gleichzeitig.
func (s *Schlange) Arbeiten(ctx context.Context) {
	frei := make(chan struct{}, s.e.Parallel)
	for {
		s.mu.Lock()
		var naechster *Auftrag
		for _, a := range s.liste {
			if a.Status == Wartet {
				naechster = a
				break
			}
		}
		if naechster != nil {
			select {
			case frei <- struct{}{}:
				lauf, abbruch := context.WithCancel(ctx)
				naechster.Status, naechster.abbruch, naechster.abbrechen = Laeuft, abbruch, false
				naechster.Schritt = "startet"
				s.laeufer.Add(1)
				s.mu.Unlock()
				s.geaendert(true)
				go func(a *Auftrag) {
					defer s.laeufer.Done()
					defer func() { <-frei; s.wecken() }()
					defer abbruch()
					s.ausfuehren(lauf, a)
				}(naechster)
				continue
			default:
			}
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-s.wecker:
		}
	}
}

func (s *Schlange) ausfuehren(ctx context.Context, a *Auftrag) {
	s.mu.Lock()
	auftrag := *a
	s.mu.Unlock()
	err := s.y.Laden(ctx, auftrag, func(m Meldung) {
		s.mu.Lock()
		m.anwenden(a)
		s.mu.Unlock()
		s.geaendert(m.Datei != "" || m.Titel != "")
	})
	s.mu.Lock()
	a.Beendet = time.Now().UTC()
	a.Tempo, a.Rest, a.Schritt, a.abbruch = 0, 0, "", nil
	switch {
	case a.abbrechen:
		a.Status = Abgebrochen
	case ctx.Err() != nil:
		// Dienst wird beendet: beim nächsten Start weiter.
		a.Status, a.Prozent = Wartet, 0
	case err != nil:
		a.Status, a.Fehler = Gescheitert, err.Error()
	default:
		a.Status, a.Prozent, a.Fehler = Fertig, 100, ""
	}
	kopie := *a
	kopie.Dateien = slices.Clone(a.Dateien)
	s.mu.Unlock()
	if kopie.Status == Fertig && s.Erledigt != nil {
		s.Erledigt(kopie)
	}
	// Teildateien bleiben nur liegen, wenn der Dienst endet: dann geht es beim Start weiter.
	if kopie.Status != Wartet {
		if err := os.RemoveAll(s.y.Zwischenordner(kopie.ID)); err != nil {
			log.Printf("Zwischenordner %s: %v", kopie.ID, err)
		}
	}
	if kopie.Status == Gescheitert {
		log.Printf("Auftrag %s gescheitert: %s", kopie.ID, kopie.Fehler)
	}
	s.geaendert(true)
}

// Abonnieren gibt einen Kanal, der bei jeder Änderung anschlägt.
func (s *Schlange) Abonnieren() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	s.mu.Lock()
	s.hoerer[c] = struct{}{}
	s.mu.Unlock()
	return c, func() {
		s.mu.Lock()
		delete(s.hoerer, c)
		s.mu.Unlock()
	}
}

// geaendert benachrichtigt die Zuhörer; sichern=true schreibt die Liste bald auf Platte.
func (s *Schlange) geaendert(sichern bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.hoerer {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	if sichern {
		if s.sichernT == nil {
			s.sichernT = time.AfterFunc(time.Second, s.sichern)
		} else {
			s.sichernT.Reset(time.Second)
		}
	}
}

func (s *Schlange) sichern() {
	s.mu.Lock()
	roh, err := json.MarshalIndent(s.liste, "", " ")
	s.mu.Unlock()
	if err != nil {
		log.Printf("Aufträge nicht gesichert: %v", err)
		return
	}
	tmp := s.datei + ".neu"
	if err := os.WriteFile(tmp, roh, 0o600); err != nil {
		log.Printf("Aufträge nicht gesichert: %v", err)
		return
	}
	if err := os.Rename(tmp, s.datei); err != nil {
		log.Printf("Aufträge nicht gesichert: %v", err)
	}
}

// Beenden wartet auf laufende Aufträge und sichert.
func (s *Schlange) Beenden() {
	s.laeufer.Wait()
	s.mu.Lock()
	if s.sichernT != nil {
		s.sichernT.Stop()
	}
	s.mu.Unlock()
	s.sichern()
}
