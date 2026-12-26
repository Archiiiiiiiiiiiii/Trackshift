#!/bin/sh
# Uses an isolated Compose project and synthetic media only.
set -eu
cd "$(dirname "$0")/.."
base=$(mktemp -d)
export HOST_CONFIG="$base/config" HOST_A="$base/a" HOST_B="$base/b" HOST_ARCHIVE="$base/archive"
export HOST_SERIES="$base/series" HOST_MOVIES="$base/movies"
export TS_PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
export TS_IMAGE="trackshift:smoke-$$" COMPOSE_PROJECT_NAME="tscheck$$"
export PUID=$(id -u) PGID=$(id -g) BIND_IP=127.0.0.1 PORT=18736
[ "$PUID" -ne 0 ] || { echo "Als normaler Docker-Benutzer ausführen"; exit 1; }
mkdir -p "$HOST_CONFIG" "$HOST_A" "$HOST_B" "$HOST_ARCHIVE" "$HOST_SERIES" "$HOST_MOVIES"
echo "Testverzeichnis $base"
trap 'docker compose down' EXIT
docker compose config -q
docker compose up -d --build --wait --wait-timeout 120
docker compose exec -T trackshift ffmpeg -v error -f lavfi -i testsrc2=s=480x270:d=18:r=25 -f lavfi -i sine=f=512:d=18 -c:v libx264 -preset ultrafast -threads 2 -c:a aac /media/a/Test.S01E01.mkv
docker compose exec -T trackshift ffmpeg -v error -i /media/a/Test.S01E01.mkv -vf scale=320:180 -c:v libx264 -threads 2 -c:a copy /media/b/Test.1x01.mkv
url=http://127.0.0.1:$PORT
curl -fsS -u "admin:$TS_PASSWORD" -H "X-TrackShift: 1" -H "Content-Type: application/json" -d '{"A":"/media/a","B":"/media/b"}' "$url/api/batch"
for i in $(seq 1 90); do
  status=$(curl -fsS -u "admin:$TS_PASSWORD" "$url/api/jobs")
  case "$status" in
    *'"State":"completed"'*) break ;;
    *'"State":"review"'*) echo "$status"; exit 1 ;;
  esac
  sleep 1
done
test -s "$HOST_SERIES/Test.S01E01.mkv"
test "$(find "$HOST_ARCHIVE" -type f -name '*.mkv' | wc -l)" -eq 2
test ! -f "$HOST_A/Test.S01E01.mkv"
test ! -f "$HOST_B/Test.1x01.mkv"
docker compose exec -T trackshift ffprobe -v error -show_entries stream=codec_name:stream_tags=language "/media/series/Test.S01E01.mkv"
echo "OK. Testdaten verbleiben in $base"
