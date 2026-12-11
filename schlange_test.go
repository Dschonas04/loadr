package main

import (
	"slices"
	"testing"
)

func TestAnlegenPrueft(t *testing.T) {
	s := &Schlange{wecker: make(chan struct{}, 1), hoerer: map[chan struct{}]struct{}{}, datei: t.TempDir() + "/a.json"}
	if _, err := s.Anlegen([]string{"file:///etc/passwd"}, "beste", "mp4", ""); err == nil {
		t.Fatal("file:// wurde angenommen")
	}
	if _, err := s.Anlegen([]string{"https://example.org/v"}, "beste", "exe", ""); err == nil {
		t.Fatal("unbekanntes Format wurde angenommen")
	}
	neu, err := s.Anlegen([]string{"https://example.org/a", " ", "https://example.org/b"}, "720", "mp4", "jonas")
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
	m, _ = auswerten("LOADR_TITEL|A|B mit Strich|NA|NA", "/d")
	if m.Titel != "A|B mit Strich" {
		t.Fatalf("Titel: %q", m.Titel)
	}
	m, _ = auswerten("LOADR_DATEI|/d/Ordner/x.mp4", "/d")
	if m.Datei != "Ordner/x.mp4" {
		t.Fatalf("Datei: %q", m.Datei)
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
