# Сборка HTTP-шлюза (gRPC-клиент к Ledger).
FROM golang:1.27-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -ldflags="-s -w" -o /out/gateway ./services/gateway/cmd/gateway

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app

COPY --from=build /out/gateway /usr/local/bin/gateway

ENV GATEWAY_PORT=8080
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/gateway"]
