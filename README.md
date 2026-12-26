# TrackShift

TrackShift kombiniert das unveränderte Video aus **A** mit der einzigen Tonspur aus **B**. Es vergleicht Bildfolgen beider Fassungen und schreibt bei ausreichend eindeutiger Übereinstimmung eine MKV mit genau einem Video und einer deutschen Standardtonspur. Für Serien und Filme, lokal auf einem Linux-Server, ohne Cloud, GPU oder laufenden Bibliotheksscan.

Die folgenden Schritte beschreiben Docker Compose. Für die optional mitgelieferten Linux-Programme gibt es eine [Anleitung ohne Docker](docs/Linux.md).

**Vor dem ersten Einsatz** bitte mit Kopien testen und ein unabhängiges Backup anlegen. Nach erfolgreicher Ausgabekontrolle **verschiebt** TrackShift beide Originale ins Archiv. Bei getrennter Einbindung der Ordner kann das eine vollständige Kopie mit anschließender Entfernung am alten Ort bedeuten. Keine automatische Löschung nach Zeitablauf.

## 1. Server vorbereiten

- Linux amd64, Kernel ab 5.6 mit `openat2`, `/proc`, Docker Engine und Compose v2 oder neuer. Für den ersten Build werden Internetzugriff und Platz für Build-Cache und Images benötigt. Das fertige Image läuft offline. Kein Docker-Socket im Container.
- Empfohlener Einstieg mit zwei CPU-Kernen und 1 GiB RAM-Limit. Für sehr große HEVC-/4K-Bilder kann mehr Speicher notwendig sein. Auf HDDs zunächst sequenziell arbeiten.
- Konfiguration, zwei Eingänge, zwei Ziele und Archiv getrennt halten. Genügend Platz für das Ergebnis sowie ggf. beide Archivkopien vorsehen. Keine verschachtelten, überlappenden oder mehrfach unter verschiedenen Namen eingebundenen Verzeichnisse. Eine Instanz pro Datenbank und Medienbestand.
- Nur vertrauenswürdige lokale Medien bereitstellen. Kopiervorgänge vor der Auswahl abschließen. Während der Verarbeitung keine Dateien, Freigaben oder Verzeichnisbäume austauschen. Anderen Diensten Schreibrechte auf das Archiv entziehen.

Beispiel für **neue** Verzeichnisse auf dem Host. UID und GID durch die Werte des eigenen Dienstkontos ersetzen. Vorhandene Bibliotheken und ihre ACLs separat prüfen.

```sh
id medien
sudo install -d -o 1000 -g 1000 -m 0750 \
  /mnt/tank/apps/trackshift /mnt/tank/inbox/video /mnt/tank/inbox/deutsch \
  /mnt/tank/media/serien /mnt/tank/media/filme /mnt/tank/archiv/trackshift
```

Der Dienst benötigt Lese- und Traversierungsrechte, Schreibrechte in den Verzeichnissen und die Berechtigung zum Verschieben der Eingänge. Keine pauschale Freigabe mit `chmod 777`. Für SQLite ein lokales, dauerhaftes Dateisystem mit Dateisperren wählen.

| Wert in .env | Beispiel auf dem Host | Im Container |
|---|---|---|
| HOST_CONFIG | /mnt/tank/apps/trackshift | /config |
| HOST_A | /mnt/tank/inbox/video | /media/a |
| HOST_B | /mnt/tank/inbox/deutsch | /media/b |
| HOST_SERIES | /mnt/tank/media/serien | /media/series |
| HOST_MOVIES | /mnt/tank/media/filme | /media/movies |
| HOST_ARCHIVE | /mnt/tank/archiv/trackshift | /media/archive |

**TrueNAS SCALE** – Auf einer Version mit Docker Compose das Projekt mit den absoluten Dataset-Pfaden des Hosts einrichten. UID/GID und die vererbbaren ACLs aller Datasets kontrollieren, auch das Entfernen von Verzeichniseinträgen. Den Container unprivilegiert betreiben. ZFS-Quoten, Snapshots, unterschiedliche Datasets und getrennte Bind-Mounts beeinflussen Platzbedarf und Verschiebungen.

Die Standardkonfiguration begrenzt Zugriffe durch einzelne Bind-Mounts. Auch im selben Pool kann `rename` zwischen Mounts scheitern. Für schnelle Verschiebungen kann man stattdessen **nur** die fünf Medien-Mounts in `compose.yml` durch einen einzigen Mount wie `/mnt/tank/trackshift-media:/media` ersetzen. Darunter müssen `a`, `b`, `series`, `movies` und `archive` als getrennte Verzeichnisse liegen. Das lohnt sich nur innerhalb desselben Dateisystems. Keine anderen vertraulichen Daten unter dem gemeinsamen Mount bereitstellen.

## 2. Installieren und anmelden

Im ausgepackten Projektverzeichnis mit `compose.yml` ausführen.

```sh
cp .env.example .env
chmod 600 .env
openssl rand -hex 24
```

1. Die generierte Zeichenfolge als `TS_PASSWORD` in `.env` einsetzen. Mindestens 16 Zeichen verwenden. Keine Zugangsdaten ins Repository übernehmen.
2. `PUID`, `PGID` und alle sechs Host-Pfade anpassen. Zeitzone ist `Europe/Berlin`. Port und Limits stehen in `PORT`, `CPUS` und `RAM`.
3. Konfiguration prüfen und starten.

```sh
docker compose config -q
docker compose up -d --build
docker compose ps
docker compose logs --tail=80 trackshift
```

4. Auf dem Server [http://127.0.0.1:8080](http://127.0.0.1:8080) öffnen. Von einem anderen Rechner z. B. `ssh -N -L 8080:127.0.0.1:8080 nutzer@nas` starten und dieselbe URL aufrufen.
5. Als **admin** mit dem gesetzten Passwort anmelden. Alle Funktionen sind diesem lokalen Administratorkonto vorbehalten. `/healthz` meldet nur die Erreichbarkeit. HTTP Basic schützt das Passwort auf dem Transportweg nicht. Bei Zugriff übers Netz TLS am eigenen Reverse Proxy einsetzen, SSE-Pufferung abschalten und die Anwendung nicht öffentlich ins Internet stellen.
6. Unter **Einstellungen** lassen sich die gebundenen Bereiche auf vorhandene Unterordner einschränken und Analysegrenzen ändern. Verzeichnisse erst wechseln, wenn laufende und pausierte Aufträge beendet sind. Neue Mounts erfordern eine Änderung der Compose-Konfiguration.

## 3. Eine Staffel verarbeiten

Beispiel aus Sicht des Containers.

```text
/media/a/Beispiel/Season 01/Beispiel.S01E01.mkv
/media/a/Beispiel/Season 01/Beispiel.S01E02.mkv
/media/b/Beispiel/Staffel 01/Folge 01.mp4
/media/b/Beispiel/Staffel 01/Folge 02.mp4
```

1. Bei **Serie** den A-Ordner `Beispiel` öffnen und **Diesen Ordner übernehmen** wählen. Anschließend den B-Ordner derselben Serie wählen. Die Navigation allein startet keinen Auftrag.
2. Die zweite Bestätigung legt den Stapel an. Sobald er angezeigt wird, kann der Browser geschlossen werden. Der Server arbeitet selbstständig weiter.
3. TrackShift erkennt u. a. `S01E01`, `s1e1`, `1x01`, `01x01`, `Season 01/Episode 01` und `Staffel 01/Folge 01`. Specials können mit `S00E…` oder im Ordner `Specials` nummeriert werden. Mehrfachfolgen und zweideutige Zuordnungen kontrollieren.
4. Unter **Übersicht** eine Zeile aufklappen, um zu pausieren, fortzusetzen oder abzubrechen. Ein unterbrochener Remux beginnt erneut. Veröffentlichung und Archivierung werden geschützt abgeschlossen.
5. Das erste Ziel ist `/media/series/Beispiel/Season 01/Beispiel.S01E01.mkv`. Der A-Dateiname bleibt bis auf die Endung erhalten.

## 4. Einen Film verarbeiten

**Film** wählen und in A und B je eine Datei oder einen vorbereiteten Filmordner mit genau einem Film übernehmen. Bei mehreren Kandidaten unter **Prüfung** die passenden Einzeldateien auswählen. Für `/media/a/Beispiel (2024).mp4` entsteht `/media/movies/Beispiel (2024)/Beispiel (2024).mkv`. Vorhandene Ordnernamen werden berücksichtigt.

## 5. Ergebnisse und Prüfung

- **0 ms** bedeutet, dass die gemessenen Bildfolgen auf der normierten Zeitachse übereinstimmen. **+500 ms** verzögert B um eine halbe Sekunde, ein negatives Vorzeichen zieht B vor. Vorlaufender Ton bleibt erhalten. Der Player kann dann zunächst Ton ohne Video abspielen.
- Die Messpunkte zeigen den Versatz zwischen den Videos. Die geschätzte Zeitauflösung ist keine Garantie für Lippensynchronität. Eine intern falsch vertonte Quelle B bleibt falsch. TrackShift prüft die gesprochene Sprache nicht. B muss genau eine gewünschte deutsche Tonspur enthalten, auch wenn deren Sprachkennzeichen fehlt.
- **Dateien zuordnen** korrigiert fehlende, doppelte oder unklare Paare. Bei unerwartet kleiner Auflösung von A die Rollen kontrollieren. Für mehrere oder fehlende Audiospuren zuerst B passend vorbereiten. Mehrere Filme im selben Ordner ggf. nacheinander einzeln auswählen.
- **Bilder abgleichen** öffnet zwei Vorschauen. In Sekunden springen, bildweise vor und zurück gehen oder ein ähnliches B-Bild suchen. Zeitstempel unter den Bildern sind echte PTS. Markiere dasselbe Ereignis an mehreren Stellen, z. B. Anfang, Mitte und Ende. **Versatz prüfen und anwenden** startet die unabhängige Prüfung erneut. Widersprüche, unbewegte Bilder oder zu wenige Belege bleiben in Prüfung.
- **Drift** bedeutet eine fortlaufende Abweichung. Dauerfaktor und geschätzter Endfehler werden angezeigt. Nur nach ausdrücklicher Bestätigung sind bei unterstützten Faktoren von 0,92 bis 1,08 zwei Verfahren möglich. Rubber Band erhält die Tonhöhe, eine Änderung der Abtastrate ändert sie mit. Beide erzeugen eine neue FLAC-Spur. Größere Dateien, Verzerrungen und lokale Abweichungen sind möglich. Eine abweichende nominale Bildrate löst allein keine Korrektur aus.
- **Unterschiedliche Schnitte** erfordern eine passendere Fassung. Es gibt keine automatische Rekonstruktion. Das System erzeugt weder Ersatzdialoge noch künstliche Stille.
- **Ziel existiert** – Die Datei wird nie überschrieben. Ein bestätigtes unverändertes Ergebnis wird erneut validiert und übersprungen. Andere Ziele nach manueller Prüfung extern sichern und verschieben, dann erneut versuchen.
- **Analysegrenze erreicht** – Suchradius, Zeitlimit oder Zahl der Fenster vorsichtig erhöhen. Bei Plattenplatz-, Zugriffs- und Validierungsfehlern zuerst den Grund beheben. Die Seite **Prüfung** benennt den betroffenen Auftrag. Andere Episoden laufen weiter.

## 6. Archiv, Wiederherstellung und Löschung

Im **Verlauf** den Auftrag aufklappen. Die beiden Originale befinden sich unter `/media/archive/<Auftrags-ID>/video-source/` und `audio-source/`. Speicherangaben beruhen auf den erfassten Dateigrößen.

1. Ausgabe in einem Player stichprobenartig prüfen. Unter **Technische Details** stehen Messpunkte, Pfade, Zeitaufwand und FFprobe-Daten.
2. Mit **Wiederherstellen** eine Datei oder mit **Beide wiederherstellen** das Paar an den Ursprungsort zurückverschieben. Vorhandene Dateien blockieren die Wiederherstellung. Die erzeugte MKV bleibt erhalten.
3. Nach externer Bereinigung **Bestand prüfen** wählen. Ersetzte oder unbekannte Dateien werden nicht automatisch gelöscht.
4. **Löschen** oder **Stapelarchiv löschen** zeigt die betroffenen Pfade zur endgültigen Freigabe. Ein Stapel muss vollständig abgeschlossen sein. Bei geänderter Ausgabe oder geänderten Archiven stoppt die Löschung. Es gibt keinen Papierkorb. Unbeteiligte Dateien und Verzeichnisse bleiben erhalten.

## 7. Wartung, Sicherung und Störungen

- **Backup** – `docker compose stop`, dann `HOST_CONFIG` einschließlich aller SQLite-Nebendateien, `.env` und die zugehörigen Medien-/Archivdaten konsistent sichern. Zugangsdaten geschützt verwahren. `docker compose start` startet die vorhandene Version wieder.
- **Update** – Nach der Sicherung neuen Quellstand einspielen, lokale `.env` behalten, `docker compose up -d --build` und `docker compose ps` ausführen. Für einen Rollback passenden Datenbankstand und Bildversion zusammen verwenden.
- **Wiederanlauf** – Dieselben Containerpfade und dieselbe Datenbank verwenden. Bereits begonnene Aufträge werden anhand des Journals fortgesetzt. Nach einem Absturz können zwei verifizierte Kopien übrig sein. In diesem Fall beide prüfen, die überzählige Datei separat sichern und den Auftrag erneut versuchen. Bei verlorener Datenbank Originale aus dem Archiv manuell anhand von Backup und Auftragsordnern zuordnen.
- **Nicht erreichbar** – Port, SSH-Tunnel, Passwort und `docker compose logs trackshift` prüfen. Bei Startfehlern Mounts und gespeicherte Unterordner kontrollieren. Bei `openat2`-Fehlern einen aktuellen Linux-Kernel und kompatibles Containerprofil verwenden. Den Container nicht privilegiert starten.
- **Hohe Last** – Zunächst ein Analyseauftrag, zwei Decoder-Threads und keine Überlappung. Auf schnellem Speicher kann die nächste Folge bereits während der Ausgabe analysiert werden. Bei hoher Suchlast oder knappem RAM die Parallelität reduzieren. Staging-Dateien mit `.partial` werden nicht an Medienbibliotheken veröffentlicht. Verwaiste Dateien nur nach Zuordnung bei gestopptem Dienst manuell prüfen.

## Technische Grenzen und Nachweise

Die Analyse ist stichprobenbasiert. Kurze abweichende Schnitte zwischen den Fenstern, wiederkehrende Szenen oder stark veränderte Bildausschnitte können unentdeckt bleiben. Stark unterschiedliche Versionen, nicht auswertbare Zeitstempel, Codec-Verzögerungen, ungewöhnliche HDR-/Rotationsdaten oder ungeeignete Container können in die Prüfung gehen. Keine vollständige Dekodierung aller Pakete im Normalbetrieb. Die Sprachkennung beweist keine tatsächliche Sprachzugehörigkeit.

Die Tests verwenden synthetisches Material. Vor produktiver Nutzung auf dem eigenen NAS mit repräsentativen Kopien prüfen. Siehe [Entwicklung und Sicherheit](docs/Entwicklung.md) sowie [Messwerte und Testanleitung](docs/Tests.md).
