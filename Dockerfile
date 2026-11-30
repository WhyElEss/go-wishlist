# Static Go binary on a small Alpine base. Builds natively for whatever
# platform Docker targets — linux/arm64 on the Raspberry Pi.

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
COPY templates ./templates
COPY static ./static
ARG VERSION=docker
# The tests run here too: the image is built on the server straight from
# GitHub, and a commit whose tests fail must not become the image.
RUN go vet ./... && \
    CGO_ENABLED=0 go test -count=1 ./... && \
    CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=${VERSION}" -trimpath -o /out/wishlist .

# Alpine 3.24 is supported until 2028-06-01 (alpinelinux.org/releases;
# 3.21 ended on 2026-11-01).
FROM alpine:3.24
# ca-certificates: TLS to shops; tzdata: TZ= for dates and logs; curl: reads
# amazon.ca pages, which answer Go's HTTP client with a stub page.
RUN apk add --no-cache ca-certificates tzdata curl
COPY --from=build /out/wishlist /usr/local/bin/wishlist

# Owned by 1000:1000 so a fresh named volume inherits a writable /data.
RUN mkdir -p /data && chown 1000:1000 /data
USER 1000:1000
ENV DATA_DIR=/data LISTEN_ADDR=:8095
VOLUME ["/data"]
EXPOSE 8095

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8095/healthz >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/wishlist"]
