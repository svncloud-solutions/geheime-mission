# Umsetzungsplan

## Reihenfolge

Je Schritt Tests und ein eigener Commit: Spiellogik, Speicher, HTTP und Sicherheit, Oberfläche, Container, Helm-Chart, CI, README.

## Aufteilung

- `internal/game`: ein `Game` mit reinen Methoden (`Claim`, `Join`, `Login`, `Release`, `Start`, `Reveal`, `SetBusted`, `SetAward`). Die Uhrzeit ist immer ein Parameter. Jede Änderung erhöht `Rev`.
- `internal/store`: Interface `Store` mit `Create`, `View`, `Update`, `Sweep`. `Update` sperrt genau ein Spiel, arbeitet auf einer Kopie, schreibt die Datei und übernimmt erst danach die Kopie. Damit sind Namenswahl und Start atomar, und ein Schreibfehler hinterlässt keinen halben Zustand.
- `internal/missions`: laden, prüfen, ziehen.
- `internal/web`: Handler, Middleware, Templates, statische Dateien. `art/` enthält die Pixelfiguren als Text, `art.go` zeichnet daraus beim Start die Szenen als SVG.

## Entscheidungen zu kleinen Lücken

| Lücke | Entscheidung |
|---|---|
| Missionsliste | Änderung des Auftrags vom 31.12.2026: Im Repository liegt nur eine kurze Beispielliste, die echte Liste kommt per ConfigMap. Format mit `saetze`, `reaktionen` und `aufgaben`, je Eintrag `text`, `hinweis` und optional `nur` (statt `tags`). IDs entfallen, stattdessen darf kein Text doppelt sein. |
| Format der ConfigMap | Gepflegt wird YAML in den Helm-Values, das Chart schreibt daraus JSON. So prüft `values.schema.json` die Liste vor der Installation, und die Anwendung braucht keine YAML-Bibliothek. |
| Rundengröße | Änderung des Auftrags vom 31.12.2026: 2 bis 12 Personen statt 3 bis 12. Die Obergrenze bleibt, weil jede Person zwei eigene Missionen braucht und das Raster auf dem Handy sonst zu lang wird. |
| Verteilung der Kategorien | Ein Satz, dazu eine Reaktion oder eine Aufgabe. Es bleiben zwei Missionen je Person. |
| Mindestzahl an Missionen | Statt 12 je Typ genügen beim Start 2, sonst wäre eine kurze eigene Liste nicht möglich. Reicht sie für eine Runde nicht, sagt das schon das Formular. |
| Themen | Ergänzung vom 31.12.2026: sieben Themen, wählbar beim Erstellen, für alle in der Runde sichtbar. Das Thema ersetzt den Schalter für Silvester. `nur` nimmt jedes Thema und `essen`. Mehrere Themen gelten als „eins davon“, `essen` kommt als Bedingung hinzu. |
| Gestaltung | Änderung vom 31.12.2026: Pixel-Look statt der Raclette-Vorlage in `design-referenz.html`. Pixelschrift nur für Titel, Überschriften und die Namen auf den Blöcken, alles andere in Figtree. Alle Figuren sind eigene Zeichnungen. |
| Bildschirmbreite | Ergänzung vom 31.12.2026: Flächen reichen immer bis zum Rand, der Inhalt ist höchstens 560 px breit. Handys mit verkleinertem Seitenzoom melden Breiten über 480 px, daran war die feste Spalte gescheitert. |
| Spielkarte am Bildschirm | Ergänzung vom 31.12.2026: „Groß anzeigen“ zeigt dieselbe Karte bildschirmfüllend auf Handy und Tablet, für alle ohne (Farb-)Drucker. Wake Lock hält den Bildschirm an. |
| Titel | Ergänzung vom 31.12.2026: freiwillig, höchstens 40 Zeichen. Er steht in der Liste, im Spiel, auf der Spielkarte und in der Linkvorschau. Ohne Titel nennt die Liste das Datum. Das Thema zeigt sich erst im Spiel. |
| Offene Spiele | Ergänzung vom 31.12.2026: Liste auf der Startseite, nur mit `listGames`/`LIST_GAMES` und ab Werk aus, weil der Link sonst der einzige Zugangsschutz ist. Höchstens 20 Einträge, aufgelöste Runden verschwinden nach einem Tag. |
| Release | Änderung vom 31.12.2026: Statt eines Tags löst eine neue Version in `Chart.yaml` auf `main` das Release aus. Das Tag entsteht erst, wenn alles veröffentlicht und signiert ist. |
| Namen beim Erstellen | Ergänzung vom 31.12.2026: freiwillig. In der Lobby können sich Personen selbst eintragen, bis 12 oder bis die Missionsliste ausgeschöpft ist. Wer sich selbst eingetragen hat und „Das bin ich nicht“ wählt, verschwindet wieder von der Liste. |
| Spielkarte | Ergänzung vom 31.12.2026: eigene Seite mit Druckansicht statt PDF-Erzeugung auf dem Server. Das Betriebssystem bringt AirPrint, PDF und Teilen mit. Keine Namen auf der Karte. |
| Gültigkeit | Ergänzung vom 31.12.2026: 7 Tage ab dem Erstellen, mindestens 24 Stunden nach der Auflösung. Die Auflösung darf bis zu 7 Tage voraus liegen. |
| Ratenlimit | Zusätzlich zu 10 pro Stunde höchstens 30 neue Spiele am Tag je Adresse, weil Spiele jetzt eine Woche liegen bleiben. |
| Zeitzone der Eingabe | `datetime-local`, immer als `Europe/Berlin` gelesen und angezeigt. |
| Start nach der Auflösungszeit | Beim Start lässt sich die Uhrzeit neu wählen. So bleiben gedruckte Karten brauchbar. Eine Uhrzeit in der Vergangenheit wird abgelehnt. |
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
| Unbekannte Felder oder Bedingungen in der Liste | Abbruch beim Start mit Fundstelle, damit Tippfehler auffallen. |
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
| Schriften | Press Start 2P, Jersey 10 und Figtree aus Fontsource 6.0.x, SIL OFL 1.1 |
| Trivy, cosign | 0.77.0, 3.1.7 |
| Playwright | 1.66.1 |

## Abnahme

| Nr. | Nachweis |
|---|---|
| 1 | `e2e/round.spec.js` „vier Handys“, zusätzlich `web.TestFullRound` |
| 2 | `store.TestConcurrentClaimHasOneWinner`, `web.TestParallelClaim`, beide mit `-race` |
| 3 | `store.TestConcurrentStartDrawsOnce`, `web.TestParallelStart`, beide mit `-race` |
| 4, 5 | `web.TestFullRound` mit gestellter Uhr |
| 6 | `game.TestLoginLock`, `web.TestLoginLock`, `e2e` „zweites Handy“ |
| 7 | `web.TestGetChangesNothing` |
| 8 | `store.TestReloadKeepsEverything`, `web.TestRestart`, Prozessneustart in `e2e`, neuer Pod in `deploy/kind-test.sh` |
| 9 | `store.TestExpiredGamesDisappear`, `web.TestExpiredLooksUnknown` |
| 10 | `web.TestNamesAreEscaped`, `e2e` „vier Handys“ mit HTML und Emoji im Namen |
| 11 | `e2e/layout.spec.js`: 320, 390 und 430 px mit 2, 4, 6, 8, 10 und 12 Personen und langen Namen, dazu neun Bildschirmgrößen vom iPhone SE bis zum Computer |
| 12 | `deploy/kind-test.sh`: `restricted` erzwungen, Probes grün, Runde über port-forward |

## Nicht geprüft

- Safari auf iOS und In-App-Browser: keine Geräte und kein WebKit verfügbar.
- AirPrint und AirDrop: Geprüft ist nur, dass die Karte in jedem Thema genau eine A4-Seite ergibt.
- Kubernetes 1.38 im Betrieb: Dafür gibt es noch kein kind-Image. Manifeste sind gegen die Schemas von 1.36, 1.37 und 1.38 geprüft, installiert wurde auf 1.37.
- HTTPRoute und Ingress mit einem echten Controller: geprüft sind Schema und Rendering.
