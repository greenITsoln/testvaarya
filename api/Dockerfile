# Production API image (Railway service root: api/). Local development uses native / compose tooling.
FROM golang:1.25-alpine AS build
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/varyaa ./cmd/varyaa

FROM alpine:3.21
RUN apk add --no-cache ca-certificates wget \
  && addgroup -S varyaa \
  && adduser -S varyaa -G varyaa
WORKDIR /app
COPY --from=build /out/varyaa /app/varyaa
RUN chown varyaa:varyaa /app/varyaa && chmod 0755 /app/varyaa
USER varyaa
ENV PORT=8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT}/livez" | grep -q '^ok$' || exit 1
ENTRYPOINT ["/app/varyaa"]