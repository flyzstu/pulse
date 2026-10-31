FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /pulse ./cmd/pulse

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /pulse /pulse
COPY --from=build /src/migrations ./migrations
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/pulse"]
