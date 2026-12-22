# Loadr

Loadr lädt Videos und Musik von YouTube und den anderen Seiten, die
[yt-dlp](https://github.com/yt-dlp/yt-dlp) kennt, in einen Ordner. Adresse
eintragen, Format und Qualität wählen, die Datei landet im Zielordner.

Server, Warteschlange, Fortschritt und Oberfläche sind in Go geschrieben, nur mit der
Standardbibliothek. Das Herunterladen selbst übernimmt yt-dlp als eigenes Programm,
ffmpeg setzt Bild und Ton zusammen und bettet Vorschaubild und Metadaten ein.

- Vorschau vor dem Laden: Titel, Kanal, Dauer, Vorschaubild, Playlist-Einträge, höchste Auflösung
- Warteschlange mit Vorschaubild, Fortschritt, Tempo und Restzeit, live im Browser
- Formate: Video MP4, Video in beliebigem Format, Audio M4A, MP3 oder Opus
- Qualität: beste oder höchstens 2160p, 1440p, 1080p, 720p, 480p, 360p
- Unterordner, nur ein Video statt der ganzen Playlist, Untertitel (Deutsch, Englisch),
  Kapitel, Werbeteile herausschneiden (SponsorBlock), Ausschnitt mit Start- und Endzeit
- mehrere Adressen auf einmal (eine je Zeile), Playlists als ein Auftrag
- Dateien als Raster mit Titelbild oder als Liste, Filter nach Art und Ordner,
  Abspielen im Browser, Herunterladen und Löschen
- Lesezeichen „Mit Loadr laden“ für die Lesezeichenleiste
- yt-dlp erneuert sich beim Start und dann täglich selbst
- Anmeldung per OpenID Connect (etwa Keycloak) und eigene Konten, beides optional

## Start

```sh
git clone https://github.com/Dschonas04/loadr.git
cd loadr
docker compose up -d
```

Danach läuft Loadr unter `http://127.0.0.1:8081`. Die Dateien landen in `./downloads`.
Das Image für amd64 und arm64 liegt unter `ghcr.io/dschonas04/loadr`.

Ohne Anmeldung kann jeder Loadr benutzen, der den Port erreicht. Für Zugriff aus dem Netz
erst unter Einstellungen → Konten ein Konto oder OpenID Connect einrichten, dann
`BINDUNG=0.0.0.0:8081` setzen.

## Einstellungen

| Variable | Standard | Wirkung |
|---|---|---|
| `LOADR_ZIEL` | `/downloads` | Zielordner |
| `LOADR_STAND` | `/state` | Aufträge, Anmeldung, Teildateien, Vorschaubilder |
| `LOADR_VORLAGE` | `%(title)s.%(ext)s` | Dateiname als [Ausgabevorlage von yt-dlp](https://github.com/yt-dlp/yt-dlp#output-template) |
| `LOADR_PARALLEL` | `2` | gleichzeitige Downloads (1 bis 16) |
| `LOADR_YTDLP_ARGS` | Vorschaubild und Metadaten einbetten | weitere Schalter für yt-dlp als JSON-Liste |
| `LOADR_POT_ADRESSE` | leer | Adresse des [bgutil-Anbieters](https://github.com/Brainicism/bgutil-ytdlp-pot-provider) für YouTube-PO-Token |
| `LOADR_AKTUALISIEREN` | `ja` | `nein` lässt yt-dlp auf dem Stand aus dem Image |
| `LOADR_JELLYFIN_ADRESSE` | leer | Jellyfin-Server, dem fertige Dateien gemeldet werden, z. B. `https://jellyfin:8096` |
| `LOADR_JELLYFIN_SCHLUESSEL` | leer | API-Schlüssel aus Jellyfin (Dashboard, API-Schlüssel) |
| `LOADR_JELLYFIN_PFAD` | leer | der Zielordner, wie Jellyfin ihn sieht, z. B. `/media/filme/Loadr` |
| `LOADR_SSO_AUS` | leer | `1` schaltet Anmeldung und Konten ab, falls man sich ausgesperrt hat |
| `LOADR_ADRESSE` | `:8081` | Adresse und Port im Container |

Der Standard für `LOADR_YTDLP_ARGS` ist
`["--embed-thumbnail","--convert-thumbnails","jpg","--embed-metadata"]`.

Das Image läuft als Benutzer `loadr` (UID 1000). Liegt der Zielordner auf einer
SMB-Freigabe, die nur root gehört, braucht der Container `user: "0:0"`, sonst scheitert
yt-dlp beim Verschieben der fertigen Datei.

## Anmeldung

Beim ersten Start steht im Log ein Link mit Einrichtungscode (`/sso/konten?code=…`).
Darüber legst du eigene Konten mit Passwort an oder trägst einen
OpenID-Connect-Anbieter ein (Aussteller, Client-ID, Geheimnis). Die Rücksprungadresse
beim Anbieter ist `https://<loadr>/sso/zurueck`. Sobald SSO an ist oder ein Konto
existiert, verlangt Loadr eine Anmeldung. Konten verwaltet danach nur, wer selbst mit
einem eigenen Konto angemeldet ist. Die Einstellung liegt in `/state/sso.json`.

Spricht Loadr den Anbieter über eine eigene CA an, braucht der Container deren
Zertifikat, etwa per `/etc/ssl/certs/ca-certificates.crt` vom Host.

## Schnittstelle

Ändernde Anfragen brauchen den Kopf `X-Loadr: 1`. Fremde Webseiten können ihn nicht
mitschicken.

| Anfrage | Wirkung |
|---|---|
| `GET /api/auftraege` | alle Aufträge, neueste zuerst |
| `POST /api/auftraege` | `{"url": "…", "format": "mp4", "qualitaet": "1080"}` stellt ein; mehrere Adressen durch Zeilenumbruch |
| `POST /api/auftraege/{id}/abbrechen` | stoppt einen Auftrag |
| `POST /api/auftraege/{id}/wiederholen` | stellt einen beendeten Auftrag neu ein |
| `DELETE /api/auftraege/{id}` | nimmt einen beendeten Auftrag aus der Liste, die Dateien bleiben |
| `GET /api/ereignisse` | Server-Sent Events mit dem Stand aller Aufträge |
| `GET /api/dateien` | Inhalt des Zielordners |
| `GET /holen/{name}` | lädt eine Datei herunter |
| `DELETE /api/dateien/{name}` | löscht eine Datei |

## Entwicklung

```sh
go test ./...
go run .   # braucht yt-dlp und ffmpeg im PATH, LOADR_ZIEL und LOADR_STAND auf beschreibbare Ordner
```

## Lizenz

MIT, siehe [LICENSE](LICENSE). yt-dlp steht unter der Unlicense, ffmpeg unter LGPL/GPL,
Deno unter MIT, das bgutil-Plugin unter GPL-3.0; sie liegen als eigene Programme im Image.
