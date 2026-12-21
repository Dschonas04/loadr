package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnlegenPrueft(t *testing.T) {
	s := &Schlange{wecker: make(chan struct{}, 1), hoerer: map[chan struct{}]struct{}{}, datei: t.TempDir() + "/a.json"}
	if _, err := s.Anlegen([]string{"file:///etc/passwd"}, "beste", "mp4", "", Optionen{}); err == nil {
		t.Fatal("file:// wurde angenommen")
	}
	if _, err := s.Anlegen([]string{"https://example.org/v"}, "beste", "exe", "", Optionen{}); err == nil {
		t.Fatal("unbekanntes Format wurde angenommen")
	}
	neu, err := s.Anlegen([]string{"https://example.org/a", " ", "https://example.org/b"}, "720", "mp4", "jonas", Optionen{})
	if err != nil || len(neu) != 2 {
		t.Fatalf("zwei Aufträge erwartet: %v %v", neu, err)
	}
	if err := s.Entfernen(neu[0].ID); err == nil {
		t.Fatal("wartender Auftrag ließ sich entfernen")
	}
	if err := s.Abbrechen(neu[0].ID); err != nil || s.Liste()[1].Status != Abgebrochen {
		t.Fatalf("Abbrechen: %v", err)
	}
	if n := s.Aufraeumen(false); n != 1 {
		t.Fatalf("Aufräumen entfernte %d", n)
	}
}

func TestFormatArgs(t *testing.T) {
	v := formatArgs("1080", "mp4")
	if !slices.Contains(v, "res:1080,ext:mp4:m4a") || !slices.Contains(v, "--merge-output-format") {
		t.Fatalf("mp4 1080: %v", v)
	}
	if a := formatArgs("1080", "mp3"); !slices.Contains(a, "-x") || slices.Contains(a, "-S") {
		t.Fatalf("mp3: %v", a)
	}
	if b := formatArgs("beste", "beliebig"); slices.Contains(b, "-S") {
		t.Fatalf("beliebig beste: %v", b)
	}
}

func TestAuswerten(t *testing.T) {
	m, ok := auswerten("LOADR_FORTSCHRITT|downloading|50|100|NA|2048.5|12|2|4", "/d")
	if !ok || m.Anteil != 0.5 || m.Nummer != 2 || m.Anzahl != 4 || m.Rest != 12 {
		t.Fatalf("Fortschritt: %+v", m)
	}
	a := &Auftrag{}
	m.anwenden(a)
	if a.Prozent != 37.5 {
		t.Fatalf("Playlist-Prozent %v, erwartet 37.5", a.Prozent)
	}
	m, _ = auswerten("LOADR_TITEL|NA|NA|212.0|https://i.ytimg.com/vi/x/max.jpg|A|B mit Strich", "/d")
	if m.Titel != "A|B mit Strich" || m.Bild != "https://i.ytimg.com/vi/x/max.jpg" || m.Dauer != 212 {
		t.Fatalf("Titel: %+v", m)
	}
	m, _ = auswerten("LOADR_TITEL|2|5|NA|NA|Teil", "/d")
	if m.Bild != "" || m.Nummer != 2 || m.Anzahl != 5 {
		t.Fatalf("Playlist-Titel: %+v", m)
	}
	m, _ = auswerten("LOADR_DATEI|/d/Ordner/x.mp4", "/d")
	if m.Datei != "Ordner/x.mp4" {
		t.Fatalf("Datei: %q", m.Datei)
	}
}

func TestDateienMitGleichemEnde(t *testing.T) {
	a := &Auftrag{}
	for _, d := range []string{"Teil 11.mp3", "1.mp3", "1.mp3"} {
		Meldung{Datei: d}.anwenden(a)
	}
	if !slices.Equal(a.Dateien, []string{"Teil 11.mp3", "1.mp3"}) {
		t.Fatalf("Dateien: %q", a.Dateien)
	}
}

// Schließt jemand die Seite, darf kein leeres Bild gemerkt werden.
func TestBildTrotzAbbruch(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ohne ffmpeg")
	}
	video := filepath.Join(t.TempDir(), "v.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:s=64x64:d=1", video).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	ctx, abbruch := context.WithCancel(t.Context())
	abbruch()
	if _, ok := NeueBilder(t.TempDir()).Holen("x", ausDatei(ctx, video)); !ok {
		t.Fatal("kein Bild nach Abbruch")
	}
}

func TestSichererName(t *testing.T) {
	for _, n := range []string{"", "..", "../etc/passwd", "a/../../b", "a\x00b"} {
		if s, ok := sichererName(n); ok && (s == "" || s[0] == '.' && s[1] == '.') {
			t.Fatalf("%q wurde zu %q", n, s)
		}
	}
	if s, ok := sichererName("a/b.mp4"); !ok || s != "a/b.mp4" {
		t.Fatalf("a/b.mp4: %q %v", s, ok)
	}
}

func TestOptionen(t *testing.T) {
	for _, o := range []Optionen{{Ordner: "../x"}, {Ordner: "a/../../b"}, {Ordner: ".versteckt"}, {Start: "1:30; rm"}, {Ende: "abc"}} {
		if err := o.pruefen(); err == nil {
			t.Fatalf("%+v wurde angenommen", o)
		}
	}
	o := Optionen{Ordner: " /Musik/Neu/ ", Start: "1:30", Ende: "90"}
	if err := o.pruefen(); err != nil || o.Ordner != "Musik/Neu" {
		t.Fatalf("gültige Optionen: %+v %v", o, err)
	}
	a := Auftrag{Format: "mp3", Optionen: Optionen{Untertitel: true, Werbung: true, NurEinzeln: true, Start: "10"}}
	args := optionArgs(a)
	if slices.Contains(args, "--embed-subs") || !slices.Contains(args, "--no-playlist") || !slices.Contains(args, "*10-inf") {
		t.Fatalf("Audio-Optionen: %v", args)
	}
	a.Format = "mp4"
	if !slices.Contains(optionArgs(a), "--embed-subs") {
		t.Fatal("Untertitel fehlen bei Video")
	}
}

func TestOeffentlich(t *testing.T) {
	for _, a := range []string{"127.0.0.1:80", "10.0.2.7:443", "192.168.1.1:80", "[::1]:80", "169.254.169.254:80", "100.64.0.1:80", "[fd00::1]:443"} {
		if oeffentlich("tcp", a, nil) == nil {
			t.Fatalf("%s gilt als öffentlich", a)
		}
	}
	if err := oeffentlich("tcp", "142.250.185.78:443", nil); err != nil {
		t.Fatal(err)
	}
}
