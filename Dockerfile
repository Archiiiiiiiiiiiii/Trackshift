FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
ENV CGO_ENABLED=0
RUN go test -short ./... && go build -trimpath -ldflags="-s -w" -o /out/trackshift ./cmd/trackshift

FROM debian:trixie-slim
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ffmpeg tzdata \
 && rm -rf /var/lib/apt/lists/* && ffmpeg -hide_banner -filters | grep rubberband && ffprobe -version
COPY --from=build /out/trackshift /usr/local/bin/trackshift
ENV TZ=Europe/Berlin TS_LISTEN=0.0.0.0:8080
USER 1000:1000
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD ["trackshift","health"]
ENTRYPOINT ["nice","-n","10","trackshift"]
