package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Jellyfin meldet fertige Dateien an einen Jellyfin-Server. Jellyfin liest
// dann nur diese Pfade ein, ohne die ganze Bibliothek zu durchsuchen; auf
// CIFS-Freigaben sieht Jellyfin neue Dateien sonst erst beim nächsten Scan.
type Jellyfin struct {
	adresse    string // z. B. https://10.0.2.7:8096
	schluessel string // API-Schlüssel aus Jellyfin (Dashboard → API-Schlüssel)
	pfad       string // LOADR_ZIEL, wie Jellyfin ihn sieht, z. B. /media/filme/MeTube
	c          *http.Client
}

// NeuesJellyfin gibt nil zurück, wenn keine Adresse eingestellt ist.
func NeuesJellyfin(adresse, schluessel, pfad string) *Jellyfin {
	if adresse == "" || schluessel == "" || pfad == "" {
		return nil
	}
	return &Jellyfin{
		adresse:    strings.TrimSuffix(adresse, "/"),
		schluessel: schluessel,
		pfad:       pfad,
		c:          &http.Client{Timeout: 20 * time.Second},
	}
}

// Melden teilt Jellyfin die neuen Dateien eines Auftrags mit. dateien sind
// relativ zum Zielordner.
func (j *Jellyfin) Melden(ctx context.Context, dateien []string) error {
	type aenderung struct {
		Path       string
		UpdateType string
	}
	var inhalt struct{ Updates []aenderung }
	for _, d := range dateien {
		if d == "" || filepath.IsAbs(d) || strings.HasPrefix(filepath.Clean(d), "..") {
			continue
		}
		inhalt.Updates = append(inhalt.Updates, aenderung{path.Join(j.pfad, filepath.ToSlash(d)), "Created"})
	}
	if len(inhalt.Updates) == 0 {
		return nil
	}
	roh, err := json.Marshal(inhalt)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, j.adresse+"/Library/Media/Updated", bytes.NewReader(roh))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Client="Loadr", Version=%q, Token=%q`, version, j.schluessel))
	res, err := j.c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("Jellyfin antwortet mit %s", res.Status)
	}
	return nil
}
