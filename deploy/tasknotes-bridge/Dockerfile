# The CLI uses the same Go toolchain as the upstream repository.
FROM golang:1.27.5-alpine@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ot/ cmd/ot/
COPY internal/ internal/
COPY skills/ skills/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=tasknotes-bridge-v0.1.1" -o /ot ./cmd/ot

FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata util-linux && addgroup -S bridge && adduser -S -G bridge bridge && mkdir -p /data/bridge && chown -R bridge:bridge /data
COPY --from=build /ot /usr/local/bin/ot
COPY deploy/tasknotes-bridge/entrypoint.sh /entrypoint.sh
RUN chmod 755 /entrypoint.sh
USER bridge
ENV OPENTODO_CONFIG=/data/config.json TZ=Europe/Berlin
ENTRYPOINT ["/entrypoint.sh"]
