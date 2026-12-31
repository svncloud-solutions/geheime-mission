# Geheime Mission

Ein Partyspiel für einen ganzen Abend. Jede Person bekommt aufs Handy zwei geheime, dumme Missionen: einen Satz und dazu eine Reaktion oder eine Aufgabe. Wer nicht auffliegt, gewinnt.

![Lobby, laufendes Spiel, Missionskarte und Spielkarte zum Drucken](docs/screenshot.png)

- 2 bis 12 Personen, ohne App und ohne Konto. Link oder QR-Code genügt.
- Sieben Themen im Pixel-Look: Party, Silvester, Weihnachten, Ostern, Frühling, Sommer, Festival.
- Spielkarte zum Drucken oder als PDF: Regeln in einfacher Sprache, mit QR-Code, eine A4-Seite.
- Namen vorher eintragen oder alle tragen sich selbst ein. Ein Spiel gilt eine Woche.
- Ein Go-Programm ohne Datenbank, etwa 5 MB Image, etwa 16 MiB Arbeitsspeicher.
- Eigene Missionen als einfache Textdatei.

## Ausprobieren

Mit Docker:

```bash
docker run --rm -p 8080:8080 -e PUBLIC_URL=http://localhost:8080 ghcr.io/svncloud-solutions/geheime-mission:0.2.0
```

Mit Go 1.27 aus dem Quellcode:

```bash
make run
```

Dann <http://localhost:8080> öffnen, für weitere Mitspielende je ein privates Fenster.

> Mit echten Handys braucht es HTTPS. Über `http://192.168.…` senden Browser die Herkunft einer Anfrage nicht vollständig mit, und die App lehnt das Erstellen ab.

## Auf Kubernetes installieren

Voraussetzungen: Kubernetes 1.36 bis 1.38, Helm 4, ein Gateway (Gateway API) oder ein Ingress-Controller mit TLS.

1. `values.yaml` anlegen, eine der beiden Varianten unten.
2. `missionen.yaml` anlegen, siehe [Eigene Missionen](#eigene-missionen). Ohne sie läuft nur die kurze Beispielliste für bis zu 5 Personen.
3. Installieren. Derselbe Befehl spielt später Änderungen ein:

```bash
helm upgrade --install party oci://ghcr.io/svncloud-solutions/charts/geheime-mission \
  --version 0.2.0 --namespace party --create-namespace \
  -f values.yaml -f missionen.yaml
```

### Variante A: HTTPRoute (Gateway API)

```yaml
publicURL: https://mission.example.org
trustProxy: true
persistence:
  enabled: true
httpRoute:
  enabled: true
  parentRefs:
    - name: mein-gateway
      namespace: gateway-system
  hostnames:
    - mission.example.org
```

### Variante B: Ingress

```yaml
publicURL: https://mission.example.org
trustProxy: true
persistence:
  enabled: true
ingress:
  enabled: true
  className: mein-ingress
  hosts:
    - mission.example.org
  tls:
    - secretName: mission-tls
      hosts: [mission.example.org]
```

### Die wichtigsten Werte

| Wert | Standard | Bedeutung |
|---|---|---|
| `publicURL` | – | Pflicht. Adresse, die auf den Handys steht, ohne Pfad. |
| `missions.saetze`, `.reaktionen`, `.aufgaben` | leer | Eigene Missionen. |
| `missions.existingConfigMap` | leer | Stattdessen eine vorhandene ConfigMap mit dem Schlüssel `missionen.json`. |
| `trustProxy` | `false` | `true`, wenn Gateway oder Ingress `X-Forwarded-For` setzen. Sonst teilen sich alle Gäste ein Limit für neue Spiele. Ohne Proxy davor nicht einschalten, sonst lässt sich das Limit umgehen. |
| `listGames` | `false` | Zeigt offene Spiele auf der Startseite, mit Namen und Link. Nur für geschlossene Netze, siehe [Sicherheit](#sicherheit-und-grenzen). |
| `persistence.enabled` | `false` | Volume statt `emptyDir`. **Für den Betrieb einschalten**: Sonst sind bei jedem neuen Pod alle Spiele weg, auch nach einem Update oder einer geänderten Missionsliste. |
| `persistence.size`, `.storageClass`, `.existingClaim` | `100Mi`, leer, leer | Größe, Klasse oder vorhandener Claim. |
| `networkPolicy.enabled` | `false` | Sperrt jeden ausgehenden Verkehr. Die App braucht keinen. |
| `image.tag`, `image.digest` | Chart-Version, leer | Image über Tag oder Digest festlegen. |
| `resources`, `goMemLimit` | 10m/32Mi, Limit 64Mi, `52MiB` | Siehe [Messwerte](#messwerte). |

Alle Werte mit Kommentaren: [`values.yaml`](deploy/helm/geheime-mission/values.yaml). Unbekannte Werte und Tippfehler lehnt das Chart ab.

Die Zahl der Replicas ist absichtlich nicht einstellbar. Alle Spiele liegen im Speicher eines einzigen Prozesses, ein zweiter Pod hätte andere Spielstände. Beim Update ist die App deshalb ein paar Sekunden nicht erreichbar, die Handys verbinden sich von selbst wieder.

## Eigene Missionen

Die mitgelieferten zwölf Missionen sind nur Beispiele. Mehr Spaß macht eine Liste, die niemand aus dem Quellcode kennt und die zu euch passt.

1. Vorlage kopieren:

   ```bash
   curl -fsSLo missionen.yaml https://raw.githubusercontent.com/svncloud-solutions/geheime-mission/main/deploy/examples/missionen.yaml
   ```

2. Einträge ersetzen und ergänzen. Je Mission zwei Zeilen:

   ```yaml
   missions:
     saetze:
       - text: '„Das erinnert mich an Kassel.“'
         hinweis: 'Bei jeder Gelegenheit. Nie erklären, warum.'
     reaktionen:
       - text: 'Anerkennend pfeifen'
         hinweis: 'Wenn jemand aufsteht. Leise, und nur einmal.'
     aufgaben:
       - text: 'Einen Stuhl loben'
         hinweis: 'Im Vorbeigehen: „Guter Stuhl.“ Mehr nicht.'
         nur: [party, sommer]
   ```

3. Mit `-f missionen.yaml` installieren wie oben. Helm legt daraus die ConfigMap an und startet die App neu, sobald sich die Liste ändert.

### Drei Arten von Missionen

| Liste | Was gehört hinein | Beispiel |
|---|---|---|
| `saetze` | Etwas, das man wörtlich sagt. | „Früher war hier mehr Licht.“ |
| `reaktionen` | Etwas, das man tut, sobald ein bestimmter Auslöser kommt. | Kurz die Augen schließen, wenn jemand „morgen“ sagt. |
| `aufgaben` | Etwas, das man von sich aus tut. | Etwas gerade rücken, das schon gerade steht. |

Jede Person bekommt **einen Satz** und dazu **eine Reaktion oder eine Aufgabe**. Keine Mission kommt in einer Runde doppelt vor.

### Felder

| Feld | Pflicht | Bedeutung |
|---|---|---|
| `text` | ja | Steht groß auf der Karte. |
| `hinweis` | nein | Wann und wie. |
| `nur` | nein | Nur in passenden Runden. Themen: `party`, `silvester`, `weihnachten`, `ostern`, `fruehling`, `sommer`, `festival`. Mehrere Themen heißen „eins davon“. Mit `essen` kommt die Mission nur dran, wenn „Wir essen zusammen“ eingeschaltet ist. |

`{jahr}` und `{naechstes_jahr}` werden durch die Jahreszahl ersetzt.

### Wie viele Missionen braucht ihr?

Eine Runde kann höchstens so groß sein wie die kürzere Hälfte der Liste. Gezählt werden nur Einträge, die zur Runde passen.

| Personen | Sätze | Reaktionen und Aufgaben zusammen |
|---|---|---|
| 4 | mindestens 4 | mindestens 4 |
| 8 | mindestens 8 | mindestens 8 |
| 12 | mindestens 12 | mindestens 12 |

Mit etwa der dreifachen Menge wiederholt sich beim nächsten Mal wenig. Reicht die Liste nicht, sagt die App das schon beim Erstellen.

Gute Missionen sind kurz, tun niemandem weh und lassen sich mehrmals am Abend machen, ohne sofort aufzufallen.

### Ohne Helm oder mit eigener ConfigMap

Außerhalb von Helm liest die App dasselbe als JSON, ohne die äußere Ebene `missions`. Vorlage: [`beispiel.json`](internal/missions/beispiel.json).

```bash
docker run --rm -p 8080:8080 -e PUBLIC_URL=http://localhost:8080 \
  -v "$PWD/missionen.json:/missionen.json:ro" -e MISSIONS_FILE=/missionen.json \
  ghcr.io/svncloud-solutions/geheime-mission:0.2.0
```

Wer die ConfigMap selbst verwaltet, etwa per GitOps, nennt sie in `missions.existingConfigMap`:

```bash
kubectl -n party create configmap meine-missionen --from-file=missionen.json
```

Nach einer Änderung dieser ConfigMap den Pod selbst neu starten. Wer die ConfigMap im Cluster lesen darf, kann auch die Missionen lesen.

## Spielkarte zeigen oder drucken

Nach dem Erstellen auf **Spielkarte zeigen oder drucken** tippen. Auf der Karte stehen keine Namen. Die Uhrzeit der Auflösung lässt sich beim Start noch ändern, dann gilt die Anzeige auf dem Handy.

- **Groß anzeigen:** Tablet oder Handy auf den Tisch stellen, alle scannen den Code vom Bildschirm. Auf dem Tablet stehen auch die acht Schritte dabei. Solange die Seite offen ist, bleibt der Bildschirm an, soweit das Gerät es zulässt.
- **Drucken:** Auf dem iPhone öffnet sich das Druckfenster von iOS: dort einen AirPrint-Drucker wählen oder über „Teilen“ das PDF per AirDrop weitergeben. Auf Android „Als PDF speichern“ wählen.

## Konfiguration ohne Helm

| Variable | Standard | Bedeutung |
|---|---|---|
| `PUBLIC_URL` | – | Pflicht. `https://host` oder für lokale Tests `http://localhost:8080`. |
| `LISTEN_ADDR` | `:8080` | Adresse und Port. |
| `DATA_DIR` | `/data` | Ordner für die Spiele, muss beschreibbar sein. |
| `MISSIONS_FILE` | leer | Eigene Missionen als JSON. Leer: Beispielliste. |
| `TRUST_PROXY` | `false` | Letzten Eintrag aus `X-Forwarded-For` als Adresse des Gasts verwenden. |
| `LIST_GAMES` | `false` | Offene Spiele auf der Startseite zeigen. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` oder `error`. |

`/healthz` und `/readyz` sind für Probes gedacht. Logs gehen als JSON nach stdout und enthalten keine Namen, Sicherheitszahlen, Tokens oder vollständigen Spiel-IDs.

## Sicherheit und Grenzen

- **Die Sicherheitszahl ist nur ein Schummelschutz.** Zwei Ziffern halten neugierige Gäste auf, keine Angreifer. Nach 3 Fehlversuchen ist der Name auf neuen Geräten 5 Minuten gesperrt, danach jeweils doppelt so lang, höchstens 60 Minuten. Angemeldete Handys funktionieren weiter und zeigen die Fehlversuche an.
- Wer den Link kennt, kann beitreten. Er enthält 120 Bit Zufall und steht in keiner Liste, solange `listGames` aus ist.
- Mit `listGames` sieht jeder Besucher der Startseite die 20 neuesten Spiele samt Titel und Namen und kann sie öffnen. Vor dem Schritt ins offene Internet wieder ausschalten.
- Ein Spiel verschwindet 7 Tage nach dem Erstellen, frühestens 24 Stunden nach der Auflösung.
- Höchstens 1000 Spiele gleichzeitig, je Adresse 10 neue Spiele pro Stunde und 30 pro Tag.
- Genau eine Instanz, keine Hochverfügbarkeit.
- Wer den Server betreibt, kann in den Dateien unter `DATA_DIR` Namen, Zahlen und Missionen lesen. Anmeldetokens liegen dort nur als Hash.
- Die Oberfläche ist für Handys gemacht. Himmel und Flächen füllen jede Breite, der Inhalt wird höchstens 560 px breit.
- Getestet ist automatisch nur Chromium. Safari auf dem iPhone wird nicht automatisch geprüft.

Eine Sicherheitslücke gefunden? Bitte über [Security Advisories](https://github.com/svncloud-solutions/geheime-mission/security/advisories/new) melden, nicht als Issue.

## Messwerte

Container mit 64 MiB Limit, Runden mit 8 Personen, gemessen am 31.12.2026 auf amd64:

| Zustand | Arbeitsspeicher (RSS) |
|---|---|
| Leerlauf | 12 MiB |
| 50 Spiele, 400 angemeldete Handys | 16 MiB |
| dieselben Handys mit etwa 1.300 Anfragen pro Sekunde | höchstens 19 MiB |

## Image und Chart prüfen

Beides ist ohne Schlüssel mit cosign signiert, die Stückliste (SBOM) hängt am Image und am Release:

```bash
cosign verify ghcr.io/svncloud-solutions/geheime-mission:0.2.0 \
  --certificate-identity-regexp '^https://github.com/svncloud-solutions/geheime-mission/\.github/workflows/release\.yml@refs/heads/main$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Entwickeln

| Befehl | Zweck |
|---|---|
| `make test` | Go-Tests mit Race-Detector |
| `make lint vuln` | gofmt, vet, staticcheck, govulncheck |
| `make e2e` | Browsertests mit Playwright, vorher einmal `npx playwright install chromium` in `e2e/` |
| `make chart` | Chart in allen Varianten prüfen, braucht helm und kubeconform |
| `make kind-test` | Runde in einem kind-Cluster mit erzwungenem `restricted` |

Es gibt keinen Build-Schritt für die Oberfläche. Die Pixelfiguren stehen als Text in [`internal/web/art`](internal/web/art), jeder Buchstabe ist eine Farbe. Aufbau und Entscheidungen: [`docs/plan.md`](docs/plan.md).

Ein Release entsteht von selbst: `version` und `appVersion` in [`Chart.yaml`](deploy/helm/geheime-mission/Chart.yaml) erhöhen und nach `main` mergen. Gibt es zu der Version noch kein Tag, prüft und veröffentlicht die Pipeline Image und Chart und legt Tag und Release an.

## Lizenz

[MIT](LICENSE). Die Schriften Press Start 2P, Jersey 10 und Figtree stehen unter der SIL Open Font License, die Texte liegen in [`internal/web/static/fonts`](internal/web/static/fonts).
