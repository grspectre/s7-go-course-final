# Сборка сервиса Ledger (gRPC + PostgreSQL + Redis).
FROM golang:1.27-alpine AS build

WORKDIR /src

# Сначала кэшируем зависимости.
COPY go.mod go.sum ./
RUN go mod download

# Затем копируем исходники и собираем бинарник.
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -ldflags="-s -w" -o /out/ledger ./services/ledger/cmd/ledger

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app

COPY --from=build /out/ledger /usr/local/bin/ledger

ENV LEDGER_GRPC_PORT=50051
EXPOSE 50051

ENTRYPOINT ["/usr/local/bin/ledger"]
