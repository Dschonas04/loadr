package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dschonas04/baukasten/sso"
)

// Der Link aus dem Log muss zur Kontenseite führen, ohne Code bleibt sie zu.
func TestKontenseiteVorDerEinrichtung(t *testing.T) {
	s := sso.NeuesSSO("Loadr", t.TempDir()+"/sso.json", "LOADR_SSO_AUS")
	d := &Dienst{sso: s}
	h := d.Wege()
	for pfad, soll := range map[string]int{
		"/sso/konten":                          http.StatusForbidden,
		"/sso/konten?code=falsch":              http.StatusForbidden,
		"/sso/konten?code=" + s.Einrichtcode(): http.StatusOK,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", pfad, nil))
		if w.Code != soll {
			t.Errorf("%s: %d, erwartet %d", pfad, w.Code, soll)
		}
	}
}
