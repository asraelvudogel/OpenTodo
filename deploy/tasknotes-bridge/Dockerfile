# The CLI uses the same Go toolchain as the upstream repository.
FROM golang:1.27.5-alpine@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ot/ cmd/ot/
COPY cmd/bridge-admin/ cmd/bridge-admin/
COPY internal/ internal/
COPY skills/ skills/
ARG BRIDGE_VERSION=0.2.2
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=tasknotes-bridge-v${BRIDGE_VERSION}" -o /ot ./cmd/ot

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bridge-admin ./cmd/bridge-admin

FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata util-linux jq curl su-exec && addgroup -g 1000 bridge && adduser -D -H -u 1000 -G bridge bridge && mkdir -p /data/bridge && chown -R bridge:bridge /data
COPY --from=build /ot /usr/local/bin/ot
COPY --from=build /bridge-admin /usr/local/bin/bridge-admin
COPY deploy/tasknotes-bridge/bootstrap.sh /bootstrap.sh
COPY deploy/tasknotes-bridge/config.sh /config.sh
COPY deploy/tasknotes-bridge/storage.sh /storage.sh
COPY deploy/tasknotes-bridge/entrypoint.sh /entrypoint.sh
COPY deploy/tasknotes-bridge/healthcheck.sh /healthcheck.sh
COPY deploy/tasknotes-bridge/compatibility.sh /compatibility.sh
COPY deploy/tasknotes-bridge/gotify.sh /gotify.sh
COPY deploy/tasknotes-bridge/notifications.sh /notifications.sh
COPY deploy/tasknotes-bridge/observability.sh /observability.sh
COPY deploy/tasknotes-bridge/admin.sh /admin.sh
COPY deploy/tasknotes-bridge/UPSTREAM_VERSION /usr/local/share/tasknotes-bridge/upstream-version
RUN sha256sum /usr/local/bin/ot | cut -d ' ' -f 1 > /usr/local/share/tasknotes-bridge/ot.sha256
RUN chmod 755 /bootstrap.sh /entrypoint.sh /healthcheck.sh
ENV OPENTODO_CONFIG=/data/config.json
EXPOSE 8081
HEALTHCHECK --interval=30s --timeout=20s --start-period=5m --retries=3 CMD ["/bootstrap.sh", "--healthcheck"]
ENTRYPOINT ["/bootstrap.sh"]
