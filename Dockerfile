FROM golang:1.24-alpine AS builder

WORKDIR /app

COPY go.mod go.sum* ./

RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -ldflags="-w -s" -o proxy proxy.go

FROM alpine:latest

RUN addgroup -g 1000 proxy && \
    adduser -D -u 1000 -G proxy proxy

WORKDIR /app

COPY --from=builder /app/proxy .

USER proxy

EXPOSE 1080

CMD ["./proxy"]
