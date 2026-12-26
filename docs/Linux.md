# Direkter Start unter Linux

Im Archiv mit den Linux-Programmen liegt die fertige Anwendung in `bin/`. Die Quellcode-ZIP enthält keine Binärdateien. Für eine eigenständige Installation müssen FFmpeg und FFprobe bereits über `PATH` erreichbar sein. Empfohlen wird FFmpeg 7 oder neuer mit Rubber Band. Für das Standardverfahren ist kein Audio-Strecker nötig. Die Bedingungen für Dateisysteme und Zugriffsrechte aus der [README](../README.md) gelten weiterhin.

Für einen ersten Test das Archiv als normaler Benutzer entpacken und im entpackten Verzeichnis ausführen. Die folgenden Befehle verwenden **neue Testverzeichnisse** und setzen das Passwort nur für diese Shell-Sitzung.

```sh
case "$(uname -m)" in
  x86_64) app=./bin/trackshift-linux-amd64 ;;
  aarch64) app=./bin/trackshift-linux-arm64 ;;
  *) echo "Architektur nicht unterstützt"; exit 1 ;;
esac
ffmpeg -version
ffprobe -version
base=$(mktemp -d)
echo "$base"
export TS_CONFIG="$base/config" TS_A="$base/a" TS_B="$base/b"
export TS_SERIES="$base/series" TS_MOVIES="$base/movies" TS_ARCHIVE="$base/archive"
mkdir "$TS_CONFIG" "$TS_A" "$TS_B" "$TS_SERIES" "$TS_MOVIES" "$TS_ARCHIVE"
export TS_PASSWORD=$(openssl rand -hex 24)
printf '%s\n' "$TS_PASSWORD"
"$app"
```

Die Weboberfläche ist auf diesem Rechner unter [127.0.0.1:8080](http://127.0.0.1:8080) erreichbar. Als `admin` mit dem ausgegebenen Einmal-Testpasswort anmelden. Für den ersten Versuch nur Kopien verwenden. Nach erfolgreichen Tests statt des temporären Basisverzeichnisses sechs feste, getrennte absolute Pfade angeben. Bei einem dauerhaften Dienst Passwort und Pfade über die geschützte Umgebung des Dienstkontos bereitstellen. Vor dem Stoppen per Strg+C oder SIGTERM warten, bis Veröffentlichungen beendet sind.

Der Linux-amd64-Build wurde in WSL2 mit synthetischen Testmedien ausgeführt. Der ARM64-Build wurde nur kompiliert. Für eine verwaltete NAS-Installation ist die Compose-Variante aus der README vorgesehen.
