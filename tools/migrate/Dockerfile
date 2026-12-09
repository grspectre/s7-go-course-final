# Контейнер применения миграций Goose (одноразовый).
FROM golang:1.27-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -ldflags="-s -w" -o /out/migrate ./tools/migrate

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app

COPY --from=build /out/migrate /usr/local/bin/migrate
COPY services/ledger/migrations /migrations

ENV GOOSE_MIGRATION_DIR=/migrations
ENTRYPOINT ["/usr/local/bin/migrate"]
CMD ["up"]
