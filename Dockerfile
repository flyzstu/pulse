# Pulse — one image: Go backend with the built PWA embedded.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN NODE_ENV=development npm ci --no-audit --no-fund
COPY web/ ./
RUN NODE_ENV=production npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
# Replace the committed placeholder with the real build; //go:embed static
# picks it up at compile time.
COPY --from=web /src/web/dist/ ./internal/httpapi/static/
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /pulse ./cmd/pulse

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /pulse /pulse
COPY --from=build /src/migrations ./migrations
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/pulse"]
