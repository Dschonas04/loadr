package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJellyfinMelden(t *testing.T) {
	var pfade []string
	var kopf string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/Library/Media/Updated" {
			t.Errorf("unerwartet: %s %s", r.Method, r.URL.Path)
		}
		kopf = r.Header.Get("Authorization")
		var b struct {
			Updates []struct{ Path, UpdateType string }
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		for _, u := range b.Updates {
			pfade = append(pfade, u.Path+"|"+u.UpdateType)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	j := NeuesJellyfin(srv.URL+"/", "geheim", "/media/filme/MeTube")
	err := j.Melden(context.Background(), []string{"Musik/Lied.mp3", "../ausserhalb.mp4", "/absolut.mp4", "Film.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pfade, ",") != "/media/filme/MeTube/Musik/Lied.mp3|Created,/media/filme/MeTube/Film.mp4|Created" {
		t.Errorf("Pfade: %v", pfade)
	}
	if !strings.Contains(kopf, `Token="geheim"`) {
		t.Errorf("Kopf: %q", kopf)
	}
	if NeuesJellyfin("", "x", "/p") != nil {
		t.Error("ohne Adresse soll Jellyfin aus sein")
	}
}
