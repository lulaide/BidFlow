FROM golang:1.26-alpine AS builder
WORKDIR /src

COPY go.mod ./
COPY main.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/demobot .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/demobot /usr/local/bin/demobot
ENTRYPOINT ["/usr/local/bin/demobot"]
