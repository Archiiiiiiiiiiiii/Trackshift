# Architektur und Betriebssicherheit

## Komponenten

Ein Go-Prozess startet den HTTP-Server und die Warteschlange. Der Build bindet das statische Frontend mit `go:embed` ein. FFmpeg und FFprobe sind lokale Unterprozesse. SQLite läuft über `modernc.org/sqlite` ohne CGo. Die beiden direkten Go-Abhängigkeiten stehen in `go.mod`, ihre Prüfsummen in `go.sum`.

| Ordner | Zuständigkeit |
|---|---|
| `cmd/trackshift` | Umgebungsvariablen, Signalbehandlung, HTTP, Healthcheck |
| `web` | Authentifizierung, JSON-API, Server-Sent Events, statische deutsche Oberfläche |
| `internal/discovery` | Rekursive Auswahl, konservative Folgennummern, Zielpfade |
| `internal/media` | Probe, PTS, Fingerabdrücke, Messungen, Remux, Container- und Dekodierprüfung |
| `internal/jobs` | Speicherung, Wiederanlauf, Zeitmessungen, Lernhistorie, Aktionen und Freigaben |
| `internal/storage` | Verzeichnisse, Identität, Platzkontrolle, Veröffentlichung und Archivtransport |
| `scripts` | Reproduzierbare Tests, Prozessmessung und Compose-Probelauf |

`Engine.Submit` ist der Einstieg unabhängig von HTTP. Die Auswahl wird rekursiv erfasst und in einer Transaktion als Stapel gespeichert. Erst nach erfolgreicher Serverantwort darf der Browser geschlossen werden. Ein Fehler einer Folge sperrt die nächste nicht. Es gibt keinen permanenten Verzeichnisscan. Die Vorschau läuft nur auf Anfrage, einzeln, mit Zeitlimit und ohne Bilddateien auf der Platte.

## Zeitachsen

Alle folgenden Größen sind in Mikrosekunden angegeben. `A0` und `B0` bezeichnen den ersten Videozeitstempel, `Ba` den Tonanfang von B.

```text
a = PTS_A - A0
b = PTS_B - B0
d = a - b
relativer Tonanfang = (Ba - B0) + d
gemeinsamer Vorlauf = max(0, -relativer Tonanfang)
Ausgabevideo = PTS_A - A0 + gemeinsamer Vorlauf
Ausgabeton   = PTS_B - B0 + d + gemeinsamer Vorlauf
```

Ein positiver Wert von `d` verzögert B. Eine gemeinsame Verschiebung verhindert negative Anfangszeiten, ohne vorlaufende Pakete zu entfernen. FFmpeg erhält `-copyts`, je Eingang ein getrenntes `-itsoffset`, explizite Indizes, keine Kapitel, keine kopierten Freitext-Tags und den Matroska-Muxer. Die absoluten PTS dürfen sich ändern. Die Nutzdaten des Videostreams bleiben kopiert. Ausgelassene Startzeiten, nicht plausible Endzeiten und nicht bestätigbare Codec-Verzögerungen führen zur Prüfung. Containerzeitbasis, Start und Ende sind keine Garantie, dass jeder Audiodecoder Priming oder Padding identisch behandelt.

Bei Drift ist `a = r · b + d`. Der erste Audiozeitpunkt relativ zum Video ist dann `r · (Ba - B0) + d`. Eine explizite Freigabe gilt nur für die gewählte Variante. Rubber Band nutzt `tempo=1/r` und gekoppelte Kanäle. Die Alternative setzt die Abtastrate auf den gerundeten Wert `sampleRate/r` und resampelt auf die ursprüngliche Rate. Beide setzen die neue PTS-Basis ausdrücklich und kodieren den Ton als FLAC. Die Rundung, die lokale Zeitverteilung des Streckers und Filterverzögerungen können Restabweichungen erzeugen. Das Verfahren ist nur bei gleichmäßiger Drift sinnvoll.

## Bildvergleich und Freigabe

1. FFprobe sammelt strukturiertes JSON samt Rohdaten, Streamindizes, Zeitbasen, Abmessungen, Bildraten, Farbe, Rotation und Audioparametern. Cover sind kein Primärvideo. Die Abweichung von Durchschnitts- und Referenzbildrate ist nur ein VFR-Hinweis. Die Datenbank hält je Pfad den aktuellen Stand. Größe, Änderungszeit, Datei-ID und ein SHA-256-Stichprobenwert aus Beginn, Mitte und Ende invalidieren den Cache.
2. Der erste Versuch nutzt die Positionen 15, 50 und 85 Prozent der kürzeren Videodauer. Eine A-Sequenz umfasst 1,35 s. B umfasst zusätzlich beidseitig 380 ms. Bei schlechten oder widersprüchlichen Stellen kommen alternative Positionen hinzu. Kandidaten stammen aus bestätigten Marken, vorherigen Messungen, Statistik, Nullpunkt, Anfangs- und Laufzeitdifferenz.
3. FFmpeg sucht vor der Eingabe, dekodiert bis zum Zeitfenster und gibt 64 × 36 Graustufen über eine Pipe aus. `settb=AVTB,showinfo` liefert die individuellen Präsentationszeitstempel. Dadurch funktionieren auch unregelmäßige Bildabstände. Die Implementierung entfernt symmetrische dunkle Ränder, mittelt benachbarte Pixel auf einem inneren 30 × 17 Raster und normalisiert Mittelwert und Norm. Das Skalarprodukt ergibt die normalisierte Korrelation.
4. Ein Bild zählt nur, wenn ihre Bildstruktur ausreichend kontrastreich und ihre beste Entsprechung von entfernteren Alternativen unterscheidbar ist. Für eine Sequenz sind mindestens fünf Paare über mindestens 400 ms mit erkennbarer Bewegung erforderlich. Die fein aufgelöste Messung verlangt im Mittel mindestens 0,87 Korrelation, 0,009 Abstand zur Alternative und mindestens 75 Prozent zeitlich konsistente Paare. Median und mediane absolute Abweichung beschreiben den regionalen Versatz.
5. Scheitern die naheliegenden Hypothesen, wachsen die Suchradien von 4 auf 16 Sekunden bis zur konfigurierten Grenze. Die Grobsuche dünnt B zeitlich aus, anschließend wird B nochmals nativ mit der bereits vorliegenden nativen A-Sequenz verglichen. Limits gelten für Zeit, Zahl der Fenster und Radius. Standard sind 150 s, 48 Fenster und 30 s. `Decoded` summiert angeforderte Fensterdauern einschließlich Überlappungen, ohne zusätzlichen Decoder-Vorlauf bis zum Keyframe.
6. Freigabe für konstante Korrektur nur mit Anfang, Mitte und Ende im überlappenden Bereich und mindestens drei räumlich im Zeitverlauf getrennten Messungen. Der gemeinsame Bereich muss mindestens 60 Prozent der kürzeren Laufzeit betragen. Maximale Abweichung vom Median 20 ms, Anfang-Ende-Unterschied höchstens 30 ms, geschätzte Zeitauflösung höchstens 36 ms. Das UI zeigt separat eine Schätzung aus halber Bilddauer plus 1 ms bzw. größerer lokaler Streuung. Diese Zahl ist kein statistisches Konfidenzintervall.
7. Bei Widersprüchen werden weitere Fenster gemessen. Erst ab fünf Punkten darf eine lineare Regression über alle Regionen eine Drift mit höchstens 20 ms größtem Residuum und mehr als 50 ms Endabweichung melden. Sprünge, zu geringe Abdeckung, schwache Befunde oder eine unklare Enddifferenz werden zurückgehalten. Ein manueller Einzelpunkt kann eine Hypothese vorgeben. Die übrige unabhängige Prüfung bleibt zwingend.

Drei Fenster sind ein Kompromiss. Ein nicht beprobter Einschub mit späterem Ausgleich lässt sich so nicht ausschließen. Stark beschnittene, neu montierte, sehr kurze oder langsame Aufnahmen sowie periodische Bildinhalte sind ungeeignet. Das Verfahren behauptet keine Millisekundengenauigkeit bei zeitlich groben Bildern.

## Lernhistorie

Jeder abgeschlossene bzw. visuell gescheiterte Versuch wird mit Serie, Staffel, technischen Merkmalen, Dateinamen, Methode, Punkten und getesteten Kandidaten gespeichert. Die letzten 300 Beobachtungen werden nach gleicher Staffel, Serie, technischem Profil und Gesamtheit gewichtet. Filme verwenden die beiden letzten Ebenen. 20-ms-Gruppen mit mindestens zwei Siegen sind erforderlich. Neuere Beispiele wiegen stärker, manuelle Ergebnisse halb so viel. Fehlversuche mindern das Gewicht, Drift ist kein Beleg für einen konstanten Wert. Nur ein klar führender Wert mit mehr als dem doppelten Gewicht des Zweitplatzierten kommt als Hinweis infrage. Zurücksetzen löscht die Statistik, nicht Jobverlauf oder Dateien.

## Dateisicherheit und Wiederanlauf

- Die fünf Mounts bilden eine feste Obergrenze für Einstellungen. Pfade müssen absolut und bereinigt sein. Symbolische Links werden abgewiesen. Linux öffnet Medien für FFmpeg über `openat2` mit `RESOLVE_NO_SYMLINKS` und reicht offene Deskriptoren über `/proc/self/fd` weiter. Protokoll- und Formatlisten schließen Wiedergabelisten und Netzwerkzugriffe aus. Eingaben aus der Weboberfläche gelangen nie in eine Shell.
- Die neue Ausgabe liegt ausschließlich neben dem Ziel und hat eine zufällige versteckte Endung `.partial`. Unter Linux wird sie exklusiv vorab angelegt, die Identität gespeichert und nur dieser bereits geöffnete Deskriptor zum Schreiben übergeben. Im Windows-Testpfad verwendet FFmpeg `-n`. Das Dateisystem muss genügend freien Platz melden. Die Schätzung für den Remux verwendet beide Eingangsgrößen plus Reserve, weshalb auch ausreichend große Ziele konservativ abgelehnt werden können. Für FLAC kann der reale Bedarf höher sein.
- Einige FFmpeg-Versionen ersetzen `deu` durch `ger`. Der begrenzte EBML-Leser verarbeitet ausschließlich den Kopf der neu erzeugten Datei. Er kontrolliert die Tracks-Prüfsumme, ersetzt bei Bedarf die drei Bytes des Audio-Sprachfelds längenneutral und aktualisiert die CRC. Anschließend wird die Datei unabhängig geprüft. Ein unerwarteter Header beendet den Auftrag vor der Veröffentlichung.
- FFprobe verifiziert Matroska, genau zwei Streams, Sprache, Standardspur, Audioformat, Videoeigenschaften, Laufzeiten und den effektiven relativen Tonanfang mit 2 ms Toleranz. FFmpeg dekodiert kurze Abschnitte am Anfang, in der Mitte und am Ende und prüft bei auseinanderliegenden Endzeiten zusätzlich die längere Spur. Erst danach werden die Quellen erneut identifiziert, die Datei synchronisiert und per `RENAME_NOREPLACE` veröffentlicht. Auf geeigneten Dateisystemen dient ein exklusiver Hardlink als Fallback.
- Originale wechseln nach der Veröffentlichung einzeln ins Archiv. Bei `EXDEV` erfolgt eine begrenzte Streaming-Kopie mit SHA-256 über die gelesenen Bytes, erneutem vollständigen Lesen der Kopie, Dateisynchronisierung, exklusivem Abschluss und erneuter Quellprüfung. Nur bei Erfolg darf die alte Datei entfernt werden. Bei einem Abbruch nach Abschluss der Kopie können zwei Exemplare verbleiben. Fehlende oder fremde Archivdateien werden nie pauschal gelöscht.
- Die Pfadprüfung setzt vertrauenswürdige lokale Verzeichnisse und Medien voraus. Sie ist keine Sandbox gegen einen Angreifer mit parallelem Schreibzugriff auf die Mounts. Zwischen Identitätsprüfung und Dateisystemaktion bleibt ein Zeitfenster. Stichproben erkennen keine absichtlich verborgenen Änderungen außerhalb der gelesenen Bereiche. Datei-IDs können sich nach einem Mountwechsel ändern. In diesem Fall ist manuelle Prüfung erforderlich.
- SQLite verwendet eine Verbindung, exklusiven Sperrmodus, WAL und volle Synchronisierung. `jobs` enthält aktuelle JSON-Zustände, `events` das Übergangsprotokoll, `config` die aktive Konfiguration, `probes` Metadaten und `history` Lernbeobachtungen. Schema 1 wird idempotent angelegt. Höhere unbekannte `user_version` verhindern den Start. Für neue Versionen vorher sichern, aufsteigende transaktionale Migrationen ergänzen, alte JSON-Datensätze einlesen und mit Wiederanlauftests prüfen.
- Beim Start werden unterbrochene Aufträge erneut eingereiht. Pausen bleiben erhalten. Nur eine zuvor validierte und identifizierte Veröffentlichung berechtigt zum Fortsetzen der Archivierung. Bestätigte Staging-Dateien werden anhand von Name und Identität verworfen. Unbekannte Reste bleiben bestehen. Es gibt keinen automatischen Archivablauf.

## Entwickeln

Go 1.27.5, FFmpeg und FFprobe mit `showinfo`, `libx264`, `rubberband` und FLAC verwenden. Für die Laufzeit reichen die im Dockerfile installierten Abhängigkeiten. Linux ist die Zielplattform. Windows dient als zusätzlicher Entwicklungs- und Testpfad.

```sh
go mod download
go build -o trackshift ./cmd/trackshift
sh scripts/verify.sh
sh scripts/runtime-check.sh ./trackshift
sh scripts/smoke.sh
```

Der direkte Serverstart benötigt `TS_PASSWORD` und existierende absolute Pfade in `TS_CONFIG`, `TS_A`, `TS_B`, `TS_SERIES`, `TS_MOVIES`, `TS_ARCHIVE`. Ohne Angabe verwendet er die Containerpfade aus der README und `TS_LISTEN=127.0.0.1:8080`. Der Image-Build setzt den Listener im Container auf alle Interfaces und Compose bindet ihn standardmäßig nur am Loopback des Hosts.

Für eine spätere Registry kann `TS_IMAGE` auf einen privaten GHCR-Tag gesetzt werden. Der lokale Build lädt nichts hoch. Ein Registry-Push ist bewusst kein Teil der Installation.
