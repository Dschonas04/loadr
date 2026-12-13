package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Vorschau zeigt, was hinter einer Adresse steckt, bevor geladen wird.
type Vorschau struct {
	Schluessel string            `json:"schluessel"`
	Titel      string            `json:"titel"`
	Kanal      string            `json:"kanal,omitempty"`
	Seite      string            `json:"seite,omitempty"` // Extraktor, etwa Youtube
	Dauer      float64           `json:"dauer,omitempty"`
	Datum      string            `json:"datum,omitempty"` // JJJJMMTT
	Aufrufe    int64             `json:"aufrufe,omitempty"`
	Bild       string            `json:"bild,omitempty"` // eigener Pfad, nie die fremde Adresse
	Playlist   bool              `json:"playlist"`
	Anzahl     int               `json:"anzahl,omitempty"`
	Hoehen     []int             `json:"hoehen,omitempty"` // verfügbare Auflösungen
	Eintraege  []VorschauEintrag `json:"eintraege,omitempty"`
}

type VorschauEintrag struct {
	Titel string  `json:"titel"`
	Dauer float64 `json:"dauer,omitempty"`
}

type ytInfo struct {
	Type          string  `json:"_type"`
	Title         string  `json:"title"`
	Uploader      string  `json:"uploader"`
	Channel       string  `json:"channel"`
	Extractor     string  `json:"extractor_key"`
	Duration      float64 `json:"duration"`
	UploadDate    string  `json:"upload_date"`
	ViewCount     int64   `json:"view_count"`
	Thumbnail     string  `json:"thumbnail"`
	PlaylistCount int     `json:"playlist_count"`
	Thumbnails    []struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"thumbnails"`
	Formats []struct {
		Height int    `json:"height"`
		VCodec string `json:"vcodec"`
	} `json:"formats"`
	Entries []ytInfo `json:"entries"`
}

// bestesBild nimmt das Vorschaubild, sonst das größte aus der Liste.
func (i ytInfo) bestesBild() string {
	if i.Thumbnail != "" {
		return i.Thumbnail
	}
	beste, flaeche := "", -1
	for _, t := range i.Thumbnails {
		if f := t.Width * t.Height; f >= flaeche && t.URL != "" {
			beste, flaeche = t.URL, f
		}
	}
	return beste
}

// Vorschauen merkt sich die Bildadressen der letzten Vorschauen eine Stunde lang.
type Vorschauen struct {
	mu   sync.Mutex
	bild map[string]vorschauBild
}

type vorschauBild struct {
	quelle string
	bis    time.Time
}

func (v *Vorschauen) merken(quelle string) string {
	if quelle == "" {
		return ""
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	jetzt := time.Now()
	for k, b := range v.bild {
		if jetzt.After(b.bis) {
			delete(v.bild, k)
		}
	}
	if v.bild == nil {
		v.bild = map[string]vorschauBild{}
	}
	k := neueID()
	v.bild[k] = vorschauBild{quelle: quelle, bis: jetzt.Add(time.Hour)}
	return k
}

func (v *Vorschauen) quelle(k string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.bild[k]
	if !ok || time.Now().After(b.bis) {
		return ""
	}
	return b.quelle
}

// Ansehen fragt yt-dlp nach den Angaben zu einer Adresse, ohne zu laden.
func (y *YtDlp) Ansehen(ctx context.Context, adresse string) (ytInfo, error) {
	var info ytInfo
	u, err := url.Parse(strings.TrimSpace(adresse))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return info, errors.New("keine gültige Adresse")
	}
	lauf, fertig := context.WithTimeout(ctx, 60*time.Second)
	defer fertig()
	args := []string{"-J", "--flat-playlist", "--no-warnings", "--color", "never",
		"--cache-dir", filepath.Join(y.e.Stand, "cache")}
	args = append(args, y.potArgs()...)
	args = append(args, "--", u.String())
	c := y.befehl(lauf, args...)
	var fehlerAus strings.Builder
	c.Stderr = &fehlerAus
	out, err := c.Output()
	if lauf.Err() != nil {
		return info, errors.New("die Seite antwortet zu langsam")
	}
	if err != nil {
		return info, errors.New(yterror(fehlerAus.String()))
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return info, errors.New("Antwort von yt-dlp nicht lesbar")
	}
	return info, nil
}

// yterror holt die letzte ERROR-Zeile aus der Ausgabe.
func yterror(s string) string {
	letzte := ""
	for z := range strings.Lines(s) {
		z = strings.TrimSpace(z)
		if strings.HasPrefix(z, "ERROR:") {
			letzte = strings.TrimSpace(strings.TrimPrefix(z, "ERROR:"))
		}
	}
	if letzte == "" {
		return "yt-dlp kennt diese Adresse nicht"
	}
	return letzte
}

func vorschauAus(info ytInfo) Vorschau {
	v := Vorschau{Titel: info.Title, Kanal: or(info.Channel, info.Uploader), Seite: info.Extractor,
		Dauer: info.Duration, Datum: info.UploadDate, Aufrufe: info.ViewCount}
	if info.Type == "playlist" || len(info.Entries) > 0 {
		v.Playlist = true
		v.Anzahl = max(info.PlaylistCount, len(info.Entries))
		for i, e := range info.Entries {
			if i == 50 {
				break
			}
			v.Eintraege = append(v.Eintraege, VorschauEintrag{Titel: e.Title, Dauer: e.Duration})
		}
	}
	hoehen := map[int]bool{}
	for _, f := range info.Formats {
		if f.Height > 0 && f.VCodec != "none" {
			hoehen[f.Height] = true
		}
	}
	for h := range hoehen {
		v.Hoehen = append(v.Hoehen, h)
	}
	slices.Sort(v.Hoehen)
	return v
}

// ---------- Bilder holen, ohne ins eigene Netz zu greifen ----------

// oeffentlich lehnt Verbindungen zu internen Adressen ab: Bildadressen kommen von fremden Seiten.
func oeffentlich(_, adresse string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(adresse)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("Adresse %s ist nicht öffentlich", host)
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1]&0xc0 == 64 { // CGNAT 100.64/10
		return fmt.Errorf("Adresse %s ist nicht öffentlich", host)
	}
	return nil
}

var bildClient = &http.Client{
	Timeout: 20 * time.Second,
	Transport: &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, Control: oeffentlich}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        8,
		IdleConnTimeout:     60 * time.Second,
	},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 3 || (r.URL.Scheme != "https" && r.URL.Scheme != "http") {
			return errors.New("zu viele Umleitungen")
		}
		return nil
	},
}

const bildHoechstens = 4 << 20

// Bilder legt Vorschaubilder im Stand-Ordner ab und liefert sie aus.
type Bilder struct {
	ordner string
	mu     sync.Mutex
	laeuft map[string]*sync.Mutex
}

func NeueBilder(stand string) *Bilder {
	o := filepath.Join(stand, "bilder")
	_ = os.MkdirAll(o, 0o755)
	return &Bilder{ordner: o, laeuft: map[string]*sync.Mutex{}}
}

func (b *Bilder) pfad(name string) string { return filepath.Join(b.ordner, name) }

func (b *Bilder) sperre(name string) *sync.Mutex {
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.laeuft[name]
	if !ok {
		m = &sync.Mutex{}
		b.laeuft[name] = m
	}
	return m
}

// Holen gibt den Pfad des Bildes; erzeugen wird nur aufgerufen, wenn es fehlt.
// Ein Fehlschlag wird als leere Datei gemerkt, damit nicht jede Anfrage es neu versucht.
func (b *Bilder) Holen(name string, erzeugen func(ziel string) error) (string, bool) {
	p := b.pfad(name)
	if info, err := os.Stat(p); err == nil {
		return p, info.Size() > 0
	}
	m := b.sperre(name)
	m.Lock()
	defer m.Unlock()
	if info, err := os.Stat(p); err == nil {
		return p, info.Size() > 0
	}
	tmp := p + ".neu"
	if err := erzeugen(tmp); err != nil {
		_ = os.Remove(tmp)
		_ = os.WriteFile(p, nil, 0o644)
		return p, false
	}
	if err := os.Rename(tmp, p); err != nil {
		return p, false
	}
	return p, true
}

func (b *Bilder) Vergessen(name string) { _ = os.Remove(b.pfad(name)) }

// ausNetz lädt ein Bild von einer öffentlichen Adresse.
func ausNetz(quelle string) func(string) error {
	return func(ziel string) error {
		u, err := url.Parse(quelle)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("ungültige Bildadresse")
		}
		r, err := bildClient.Get(u.String())
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			return fmt.Errorf("Bild: %s", r.Status)
		}
		roh, err := io.ReadAll(io.LimitReader(r.Body, bildHoechstens+1))
		if err != nil {
			return err
		}
		if len(roh) > bildHoechstens {
			return errors.New("Bild zu groß")
		}
		if !strings.HasPrefix(http.DetectContentType(roh), "image/") {
			return errors.New("kein Bild")
		}
		return os.WriteFile(ziel, roh, 0o644)
	}
}

// ausDatei holt das eingebettete Titelbild einer Video- oder Audiodatei mit ffmpeg,
// sonst ein Bild aus den ersten Sekunden des Videos.
func ausDatei(ctx context.Context, datei string) func(string) error {
	return func(ziel string) error {
		versuch := func(args ...string) error {
			lauf, fertig := context.WithTimeout(ctx, 20*time.Second)
			defer fertig()
			alle := append([]string{"-nostdin", "-v", "error", "-y"}, args...)
			alle = append(alle, "-frames:v", "1", "-vf", "scale='min(640,iw)':-2", "-f", "image2", "-c:v", "mjpeg", ziel)
			c := exec.CommandContext(lauf, "ffmpeg", alle...)
			out, err := c.CombinedOutput()
			if err != nil {
				return fmt.Errorf("ffmpeg: %v %s", err, strings.TrimSpace(string(out)))
			}
			if info, err := os.Stat(ziel); err != nil || info.Size() == 0 {
				return errors.New("ffmpeg: kein Bild")
			}
			return nil
		}
		// Nur lokale Dateien: eine als .mp4 getarnte Playlist dürfte sonst Adressen im Netz öffnen.
		nurDatei := []string{"-protocol_whitelist", "file"}
		if spur := titelbildSpur(ctx, datei); spur != "" {
			if err := versuch(append(nurDatei, "-i", datei, "-map", "0:"+spur)...); err == nil {
				return nil
			}
		}
		if err := versuch(append(nurDatei, "-ss", "8", "-i", datei, "-map", "0:v:0")...); err == nil {
			return nil
		}
		return versuch(append(nurDatei, "-i", datei, "-map", "0:v:0")...) // kürzer als 8 s
	}
}

// titelbildSpur sucht die Spur mit dem eingebetteten Titelbild (attached_pic).
func titelbildSpur(ctx context.Context, datei string) string {
	lauf, fertig := context.WithTimeout(ctx, 10*time.Second)
	defer fertig()
	out, err := exec.CommandContext(lauf, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-select_streams", "v",
		"-show_entries", "stream=index:stream_disposition=attached_pic", "-of", "csv=p=0", datei).Output()
	if err != nil {
		return ""
	}
	for z := range strings.Lines(string(out)) {
		teile := strings.Split(strings.TrimSpace(z), ",")
		if len(teile) == 2 && teile[1] == "1" {
			if _, err := strconv.Atoi(teile[0]); err == nil {
				return teile[0]
			}
		}
	}
	return ""
}
