# Umsetzungsplan

## Reihenfolge

Je Schritt Tests und ein eigener Commit: Spiellogik, Speicher, HTTP und Sicherheit, Oberfläche, Container, Helm-Chart, CI, README.

## Aufteilung

- `internal/game`: ein `Game` mit reinen Methoden (`Claim`, `Login`, `Release`, `Start`, `Reveal`, `SetBusted`, `SetAward`). Die Uhrzeit ist immer ein Parameter. Jede Änderung erhöht `Rev`.
- `internal/store`: Interface `Store` mit `Create`, `View`, `Update`, `Sweep`. `Update` sperrt genau ein Spiel, arbeitet auf einer Kopie, schreibt die Datei und übernimmt erst danach die Kopie. Damit sind Namenswahl und Start atomar, und ein Schreibfehler hinterlässt keinen halben Zustand.
- `internal/missions`: laden, prüfen, ziehen.
- `internal/web`: Handler, Middleware, Templates, statische Dateien.

## Entscheidungen zu kleinen Lücken

| Lücke | Entscheidung |
|---|---|
| Ablage von `missions.json` | Nur unter `internal/missions/`. `go:embed` erreicht `docs/` nicht, eine zweite Kopie würde auseinanderlaufen. |
| Zeitzone der Eingabe | `datetime-local`, immer als `Europe/Berlin` gelesen und angezeigt. |
| Start nach der Auflösungszeit | Wird abgelehnt, sonst wäre die Runde sofort zu Ende. Die Lobby sagt, dass ein neues Spiel nötig ist. |
| Sperre läuft noch, richtige Zahl | Wird abgelehnt, ohne die Zahl zu prüfen. Versuche während der Sperre zählen nicht mit. |
| Hinweis auf Fehlversuche | Eigener Zähler, der eine erfolgreiche Anmeldung übersteht. Sonst könnte jemand seine Spuren durch richtiges Raten löschen. |
| Antwort auf „Namen wählen“ geht im Funkloch verloren | Der Client schickt einen zufälligen Schlüssel mit und darf die Anfrage damit wiederholen. Ohne das wäre der Name belegt, ohne dass jemand die Zahl kennt. |
| Mehrere Geräte je Person | Erlaubt, höchstens 10. Danach fällt das älteste heraus. |
| Ein Gerät, zweiter Name | Abgelehnt, solange das Gerät im selben Spiel angemeldet ist. |
| Missionen in der Auflösung | Die API liefert sie erst nach „Aufdecken“ der jeweiligen Person und nur an Angemeldete. |
| Polling im laufenden Spiel | Keins. Ein einzelner Abruf erfolgt, wenn die Seite wieder sichtbar wird und wenn die Auflösungszeit erreicht ist. |
| `X-Forwarded-For` | Der letzte Eintrag zählt, ihn hat der eigene Proxy angehängt. Alles davor kann der Client fälschen. |
| Ratenlimit bei IPv6 | Je `/64`, weil ein Anschluss meist das ganze Netz besitzt. |
| Spiel-ID | 120 Bit als Base32 in Kleinbuchstaben. Base64 kann auf `-` oder `_` enden, das schneiden manche Messenger vom Link ab. |
| Unbekannter Tag in einer eigenen Liste | Warnung im Log, die Mission wird nie gezogen. |
| Unicode in Namen | Leerraum wird zusammengefasst, Steuer- und Richtungszeichen werden abgelehnt. Keine NFC-Normalisierung, sie steckt nicht in der Standardbibliothek. |
| Lizenz des Projekts | MIT, weil nichts vorgegeben war. |
| Browsertests | Playwright unter `e2e/`, nur Entwicklungsabhängigkeit. Der Ordner ergänzt die vorgegebene Struktur. |

## Geprüfte Versionen (Stand 31.12.2026)

| Baustein | Version |
|---|---|
| Go | 1.27.5 |
| QR-Bibliothek | `github.com/piglig/go-qr` v1.1.0, MIT, 29.05.2026, keine Laufzeitabhängigkeiten. Verworfen: `skip2/go-qrcode` (letzter Stand 2020), `rsc.io/qr` (2018) |
| Kubernetes | 1.36.8, 1.37.4, 1.38.0 |
| Helm | 4.3.3 |
| kind | 0.33.0, neuestes Knoten-Image 1.37.0 |
| kubeconform | 0.8.0 |
| Gateway API | 1.7.1 |
| Schriften | Lilita One und Figtree aus Fontsource 6.0.x, SIL OFL 1.1 |
