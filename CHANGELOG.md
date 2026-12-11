# Änderungen

## 1.0.1

- SSO-Sitzungen gelten nicht mehr, sobald SSO in den Einstellungen aus ist (vorher bis zu 14 Tage weiter)

## 1.0.0

- Warteschlange mit Fortschritt (Server-Sent Events), Abbrechen, Wiederholen, Aufräumen
- Formate MP4, Video beliebig, M4A, MP3, Opus; Qualität bis 2160p
- Playlists als ein Auftrag mit allen Dateien
- Dateiliste des Zielordners mit Suche, Herunterladen und Löschen
- yt-dlp aktualisiert sich beim Start und täglich selbst
- PO-Token für YouTube über bgutil-ytdlp-pot-provider (optional)
- Anmeldung per OpenID Connect und eigenen Konten (`sso.go`), Notaus `LOADR_SSO_AUS=1`
