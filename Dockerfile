FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X main.version=$VERSION" -o /sungrow .

FROM scratch

ARG VERSION=dev
LABEL org.opencontainers.image.source="https://github.com/jpillora/sungrow-homeassistant-addon" \
      org.opencontainers.image.title="Sungrow iSolarCloud" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.licenses="GPL-2.0-only" \
      io.hass.type="addon" \
      io.hass.version="$VERSION"

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /sungrow /sungrow
ENTRYPOINT ["/sungrow"]
