#!/bin/sh
# Linux, FFmpeg and curl. Pass the built executable as the first argument.
set -eu
binary=${1:-./trackshift}
root=$(mktemp -d)
export TS_A="$root/a" TS_B="$root/b" TS_SERIES="$root/series" TS_MOVIES="$root/movies" TS_ARCHIVE="$root/archive" TS_CONFIG="$root/config"
export TS_PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
export TS_LISTEN=127.0.0.1:18738
mkdir "$TS_A" "$TS_B" "$TS_SERIES" "$TS_MOVIES" "$TS_ARCHIVE" "$TS_CONFIG"
ffmpeg -v error -f lavfi -i testsrc2=s=480x270:d=18:r=25 -f lavfi -i sine=f=512:d=18 -c:v libx264 -preset ultrafast -threads 2 -c:a aac "$TS_A/Test.S01E01.mkv"
ffmpeg -v error -i "$TS_A/Test.S01E01.mkv" -vf scale=320:180 -c:v libx264 -threads 2 -c:a copy "$TS_B/Test.1x01.mkv"
"$binary" >"$root/log" 2>&1 &
pid=$!
trap 'kill -TERM "$pid" 2>/dev/null || true' EXIT
sleep 1
kill -0 "$pid"
"$binary" health
ticks(){ awk '{print $14+$15}' "/proc/$pid/stat"; }
before=$(ticks)
sleep 10
echo "idle ticks over 10s $(( $(ticks) - before )) at $(getconf CLK_TCK) ticks/s"
grep -E 'VmRSS|VmHWM' "/proc/$pid/status"
url=http://$TS_LISTEN
curl -fsS -u "admin:$TS_PASSWORD" -H "X-TrackShift: 1" -H "Content-Type: application/json" \
 -d "{\"A\":\"$TS_A\",\"B\":\"$TS_B\"}" "$url/api/batch"
echo
for i in $(seq 1 120); do
  status=$(curl -fsS -u "admin:$TS_PASSWORD" "$url/api/jobs")
  case "$status" in
    *'"State":"completed"'*) break ;;
    *'"State":"review"'*) echo "$status"; exit 1 ;;
  esac
  sleep 1
done
echo "$status" | grep -q '"State":"completed"'
grep -E 'VmRSS|VmHWM' "/proc/$pid/status"
test -s "$TS_SERIES/Test.S01E01.mkv"
test "$(find "$TS_ARCHIVE" -type f -name '*.mkv' | wc -l)" -eq 2
ffprobe -v error -show_entries stream=codec_name:stream_tags=language "$TS_SERIES/Test.S01E01.mkv"
kill -TERM "$pid"
wait "$pid"
trap - EXIT
echo "Testverzeichnis $root"
