# syntax=docker/dockerfile:1
# One multi-stage build, one target per component (Arch §10.3). Built from vendor/, CGO off, -trimpath.

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-mod=vendor GOTOOLCHAIN=local
COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/... && \
    mkdir -p /out/empty

FROM gcr.io/distroless/static-debian12:nonroot AS airlock-core
COPY --from=build /out/airlock-core /usr/local/bin/airlock-core
# Pre-created so a fresh named volume mounted here is owned by the nonroot user.
COPY --from=build --chown=65532:65532 /out/empty /var/log/airlock
USER 65532:65532
EXPOSE 7000
ENTRYPOINT ["/usr/local/bin/airlock-core"]
CMD ["serve"]

FROM gcr.io/distroless/static-debian12:nonroot AS airlock-ssh-gateway
COPY --from=build /out/airlock-ssh-gateway /usr/local/bin/airlock-ssh-gateway
COPY --from=build --chown=65532:65532 /out/empty /data
USER 65532:65532
EXPOSE 2222
ENTRYPOINT ["/usr/local/bin/airlock-ssh-gateway"]

FROM gcr.io/distroless/static-debian12:nonroot AS airlock-web-gateway
COPY --from=build /out/airlock-web-gateway /usr/local/bin/airlock-web-gateway
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/airlock-web-gateway"]

# airlock-init is injected into session containers; this image only carries the static binary.
FROM scratch AS airlock-init
COPY --from=build /out/airlock-init /airlock-init
ENTRYPOINT ["/airlock-init"]
