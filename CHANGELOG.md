# Änderungen

## 1.6.0 (2026-12-26)

- Aussehen nach dem Designsystem im Baukasten 0.14.1
- Warteschlange und Erledigtes als ruhige Listen mit Trennlinien. Der Zustand ist normaler Text mit einem kleinen Quadrat davor, bunte Schrift und farbige Rahmen entfallen
- Länge und Dateityp stehen in der Textzeile statt in einem Kasten auf dem Bild
- Einstellungen in schmaleren Karten, Größen in der Dateiliste rechtsbündig unter ihrer Überschrift
- Anmeldung: der Baukasten bringt Argon2id, einen freiwilligen zweiten Faktor (TOTP) und eine neu gegliederte Kontenseite mit

## 1.5.1

- Anmeldung: Verwalter aus der SSO-Einstellung (`verwalter` in sso.json) dürfen auch über SSO Konten und Anmeldung ändern (Baukasten 0.9.1)

## 1.5.0

- Aussehen wie Nexora: warmes Hellgrau, helle Seitenleiste, runde Ecken. Schwarz bleibt der Akzent, die Linien-Symbole bleiben. Grauweiß, Reinweiß und Dunkel sind wieder wählbar.

## 1.4.0

- Schwarz und Weiß statt Blau: schwarze Seitenleiste, schwarze Knöpfe, im dunklen Ton weiße. Ein anderer Akzent bleibt im Kontomenü wählbar.
- Linien-Symbole (Lucide) in Menü und Knöpfen statt Schriftzeichen.
- Die Akzentfarben im Kontomenü waren leere Felder, weil die Content-Security-Policy die Farbe im HTML verbot.

## 1.3.0

- Neues Aussehen aus dem Baukasten: farbige Seitenleiste, gerade Kanten, dichtere Tabellen, hell oder dunkel. Der Ton Grauweiß entfällt. Rahmen und Stil sind keine eigene Kopie mehr.
- Der Einrichtungslink aus dem Log (`/sso/konten?code=…`) endete mit „Nicht freigegeben“, ein erstes Konto ließ sich nicht anlegen. Konten verwalten danach nur eigene Konten, nicht Nutzer vom Anbieter.

## 1.2.3

- Playlists: Dateien, deren Name das Ende eines anderen Namens ist (`1.mp3` nach `Teil 11.mp3`), fehlten in der Dateiliste des Auftrags und in der Meldung an Jellyfin
- Titelbilder: Wer die Seite Dateien verließ, während ein Bild entstand, sah für diese Datei dauerhaft kein Bild mehr
- Code vereinfacht: Hilfen aus dem Baukasten (`web`) und der Standardbibliothek statt eigener Kopien

## 1.2.2

- SSO: eigene Keks-Namen je App. Apps auf demselben Host überschrieben sich Sitzung und Rückweg, die Anmeldung endete mit „Die Anmeldung ist abgelaufen“. Einmal neu anmelden nötig.

## 1.2.1

- Anmeldung über einen anderen Hostnamen als die eingestellte Adresse (z. B. vm-debian-docker statt 10.0.2.7) endete mit „Die Anmeldung ist abgelaufen“. Der Start wechselt jetzt zuerst zur eingestellten Adresse.

## 1.2.0

- Meldet fertige Dateien an Jellyfin, die Bibliothek zeigt sie sofort ohne vollen Scan (`LOADR_JELLYFIN_*`)
- CI: gemeinsame Prüfung aus dem Baukasten

## 1.1.1

- Titelbild aus der Datei über ffprobe gefunden; ffmpeg liest dabei nur lokale Dateien
- Adresse aus dem Lesezeichen: Vorschau erst nach Klick

## 1.1.0

- Vorschau vor dem Laden: Titel, Kanal, Dauer, Vorschaubild, Playlist-Einträge, verfügbare Auflösung
- Vorschaubilder in der Warteschlange und als Raster unter Dateien (Titelbild aus der Datei per ffmpeg)
- Abspielen im Browser für Video und Audio
- Weitere Optionen: Unterordner, nur ein Video statt Playlist, Untertitel, Kapitel, SponsorBlock, Ausschnitt
- Kennzahlen und freier Platz im Zielordner, Suche bei den erledigten Aufträgen, alle Fehler auf einmal wiederholen
- Lesezeichen „Mit Loadr laden“, Einfügen-Knopf, Adresse per Ziehen und Ablegen
- Bilder fremder Seiten holt Loadr selbst und nur von öffentlichen Adressen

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
