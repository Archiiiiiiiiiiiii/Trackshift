# Testprotokoll und Messungen

Stand der lokalen Abnahme am 26.12.2026. **Kein Nachweis einer Produktionsfreigabe.** Alle Messungen stammen aus synthetischen Testläufen auf einem Entwicklungsrechner. Keine privaten Medien und keine aus dem Netz bezogenen Film- oder Tonbeispiele.

## Reproduzieren

Linux amd64, Go 1.27.5 und eine FFmpeg-Installation mit FFprobe, libx264, AAC, FLAC und Rubber Band verwenden. Die Skripte für den HTTP-Test und den Container benötigen zusätzlich curl.

```sh
go mod verify
go vet ./...
go test -count=1 -p 1 -v -timeout 5m ./...
TRACKSHIFT_BENCH=1 go test -count=1 -p 1 -v -run 'TestThroughput|TestMeasurements' ./internal/jobs ./internal/media
go build -trimpath -o trackshift ./cmd/trackshift
sh scripts/runtime-check.sh ./trackshift
```

`sh scripts/verify.sh` bündelt die Go-Prüfungen und Benchmarks. `go test -short ./...` lässt die FFmpeg-Integration aus. Für den separaten Linux-Prozesstest Port 18738 frei halten. Er erzeugt nur temporäre Testdaten, startet den echten Dienst mit zufälligem Passwort, misst zehn Sekunden Leerlauf, sendet einen Auftrag, prüft beide Archivdateien, liest die Ausgabe mit FFprobe und beendet den Dienst über SIGTERM. Er gibt den Testordner zur Nachkontrolle aus.

Für die **hier nicht ausgeführte Docker-Prüfung** auf einer Maschine mit Docker Engine und Compose als normaler Benutzer mit Docker-Zugriff und freiem Port 18736 ausführen.

```sh
sh scripts/smoke.sh
```

Das Skript verwendet einen eigenen Projektnamen, temporäre Mounts und synthetische Eingänge. Es baut das Image, wartet auf den Healthcheck, prüft Ausgabe und Archivierung über getrennte Mounts und beendet das Testprojekt. Die Testdateien bleiben im ausgegebenen temporären Ordner. Alternativ die Installationsanleitung mit eigenen Testkopien durchgehen.

## Ausgeführte Prüfungen

- Windows x64, Intel Core i9-10900K, 20 logische Prozessoren, Go 1.27.5, FFmpeg 8.1.2. Build, Go-Tests und statische Prüfung. Die Windows-Umgebung erlaubte dem Testkonto keine Symlink-Erzeugung. Dieser Zweig lief unter Linux.
- Ubuntu 22.04 unter WSL2, linux/amd64, Go-Testprogramme mit deaktiviertem CGo, FFmpeg/FFprobe BtbN GPL `N-130772-g8f210b5753-20261225`. Die Tests liefen im Linux-Dateisystem. Erfolgreich waren alle fünf Pakete einschließlich der Benchmarks, tatsächlicher Dateisystemwechsel zwischen `/tmp` und `/dev/shm` und der separate Prozess-/HTTP-Test.
- Browser-Stichprobe auf Windows über einen temporären Loopback-Testproxy nur für die synthetischen Eingänge. Auswahl A startete keinen Auftrag. Nach Bestätigung von B erschien der Auftrag per SSE im Verlauf, mit erkanntem `S01E01`, Ziel und zwei Archivpfaden. Einstellungen wurden geöffnet. Zugriffsschutz, unbeabsichtigtes Starten beim Browsen und fehlende Anforderungsheader sind zusätzlich per HTTP-Handler-Test abgedeckt. Keine vollständige Browserautomation jedes Editor- und Löschdialogs.
- Folgenkennungen, Dubletten, falsche Verzeichnisse, Pausieren/Fortsetzen, Abbruch, Konflikte, unerwartete Dateiänderungen, exklusive Veröffentlichung, Wiederanlauf während Remux und Archivierung, Wiederherstellung, extern entferntes Archiv, Löschfreigabe, fremde Dateien, simulierte Berechtigungsfehler, Platzmangel und Kopierabbruch. Die Unterbrechungen werden aus gespeicherten Zuständen rekonstruiert. Keine echten Stromausfälle.
- Cache, Ausreißer, geänderte Muster, negative Rückmeldung, Zurücksetzen und falsche historische Kandidaten. Eine gute Vorhersage darf nur die Zahl der nötigen Fenster senken.
- Docker Compose v5.8.1 hat `compose.yml` mit dem Beispielprofil und einem temporären Passwort per `config -q` akzeptiert. Die Shellskripte wurden syntaktisch überprüft. Docker-Daemon und Docker-Socket waren nicht verfügbar. Image-Build, tatsächlicher Compose-Start und TrueNAS bleiben offen.

## Synchronisation

Die Testquelle ist ein programmgeneriertes Muster mit Bewegung und wechselnden Flächen. 16 s, 192 × 108, H.264, meist 25 fps, teilweise 40 oder 50 fps, PCM 48 kHz. Die Zeitfunktion ist vor dem Kodieren festgelegt. Quelle B enthält einen separat erzeugten Impuls, dessen Sollposition auf A bekannt ist. Im fertigen MKV wird der Ton unabhängig dekodiert und der erste Impuls anhand der Samples und der Ausgabestartzeiten gemessen. Der Vergleich der SHA-256-Werte der per Stream Copy gelesenen Videopakete überprüft zusätzlich die Videonutzdaten. Eine gesonderte Eingabe enthält Untertitel, einen Anhang und geänderte Streamreihenfolge.

**21 Hauptfälle** in `TestMedia`. Die Tabelle zeigt den Linux-Lauf. Die Messwerte beschreiben genau den Testimpuls, keine Garantie über das gesamte Video.

| Fall | Ergebnis |
|---|---|
| 0, +40, −40, +125, −250, −1.200, +2.420, +5.200 ms | Impuls jeweils 0 ms vom Soll |
| +500 ms bei 25 fps | +480 ms ermittelt, Impuls 20 ms zu früh |
| Startzeit ungleich null, Ton früher/später, Balken und Skalierung, Schwarz am Anfang, VFR, gekürztes Videoende | Impuls jeweils 0 ms vom Soll |
| Statisch, fremder Inhalt, nur identische Einleitung, fehlende oder zusätzliche Szene | 5 von 5 zurückgehalten |
| 4 % lineare Zeitänderung | Drift erkannt, keine automatische Korrektur. Mit expliziter Wahl im Test −3,901 ms bei geänderter Tonhöhe und −9,172 ms mit Tonhöhenerhaltung |

Damit lagen **15 von 15 regulär unterstützten Fällen** innerhalb der Zielabweichung von 20 ms. **0 von 6 negativen Hauptfällen** wurden fälschlich automatisch freigegeben, einschließlich des Driftfalls. Die Anzahl ist klein und kein statistischer Beleg für die Fehlerrate auf echten Filmen. Zusätzliche Wiederholungen mit falschem Lernwert wurden nicht doppelt gezählt. Ein Test mit `atempo` hatte unter Windows 26,375 ms verfehlt. Der ausgelieferte Filter Rubber Band erreichte bei diesem Test 9,563 ms unter Windows. Ein abweichender Sprachcode in einem neueren FFmpeg-Build wurde ebenfalls vor Auslieferung korrigiert und erneut getestet.

## Lokale Leistungswerte

Das abschließende, mit `-trimpath -ldflags="-s -w"` gebaute Linux-amd64-Programm durchlief den HTTP-Test erneut. Der zweite Prozess meldete 12.424 KiB RSS im Leerlauf, 17.200 KiB Spitzenwert und 0 CPU-Ticks in 10 s. Die MKV enthielt H.264 und AAC mit `deu`. Für Linux-arm64 war der Cross-Build erfolgreich, ein Lauf auf ARM-Hardware wurde nicht geprüft.

Einzellauf unter WSL2, zwei Decoder-Threads, temporäre Linux-Dateien. Der Betriebssystem-Dateicache wurde nicht geleert. „Leer“ meint einen leeren TrackShift-Metadatencache. Die angegebenen Fensterzeiten summieren beide Quellen. Decodervorlauf und mehrfach gelesene GOPs können den realen Aufwand erhöhen.

| Messung | Beobachtung |
|---|---|
| 16-s-Muster, bereits synchron | 96,5 ms, 6 Fenster, 10,38 s angeforderter Bildinhalt |
| Suche nach +2.420 ms | 157,5 ms, 8 Fenster, 18,49 s |
| Gleicher Versatz als historischer Hinweis | 102,7 ms, 6 Fenster, 9,30 s |
| Direkter FFmpeg-Remux auf denselben Eingängen und demselben Speicher | 45,6 ms, 37,45 MiB/s |
| TrackShift-Remux ohne Analyse und Kontrolle | 45,2 ms, 37,82 MiB/s |
| Ausgabeprüfung des synchronen Musters | 47,6 ms |
| Temporäre Ausgabe vor Veröffentlichung | 1.790.308 Bytes, keine Rohbild- oder Tondateien |
| Probe einer unveränderten Datei, leer / aus SQLite | 14,64 ms / 0,087 ms |
| 3 Aufträge, sequenziell / überlappt | 1,346 s / 0,933 s |
| 10 s Leerlauf, Hauptprozess | 0 gemessene CPU-Ticks bei 100 Hz, 12.708 KiB RSS |
| Spitze beim HTTP-Probelauf, Hauptprozess | 19.016 KiB VmHWM, ohne FFmpeg-Kindprozesse |

Der Stapeltest verwendet drei 18-s-Paare mit `testsrc2`, H.264, 480 × 270 und 320 × 180, AAC-Sinuston und 25 fps. Sequenziell pro Auftrag benötigten die beiden Probes 27–29 ms, der Vergleich 197–202 ms, der Remux 52–55 ms, die Validierung 113–115 ms und die Archivierung 15–19 ms. Die Erfassung der drei Paare lag unter der Millisekundenauflösung des Jobprotokolls. Beim HTTP-Test enthielt die Ausgabe genau H.264 und AAC mit `deu`.

In diesen kleinen Beispielen dominieren Bildanalyse und Ausgabekontrolle. Die Differenz von weniger als 1 ms zwischen den Remux-Läufen ist keine belastbare Beschleunigung. Die Daten sagen wenig über mehrstündige Inhalte, langsame HDDs, HEVC, HDR, ZFS und konkurrierende Bibliotheksdienste aus. Der maximale Speicherverbrauch des ganzen Containers einschließlich Decoder muss auf dem Zielserver gemessen werden, z. B. mit `docker stats`. Nächste sinnvolle Messungen sind unterschiedliche GOP-Längen, kalte Dateicaches, größere Bildformate und ein getrenntes ZFS-Archiv. Erst danach lohnt sich eine Änderung der Parallelität oder ein zusätzlicher Fenster-Cache.
