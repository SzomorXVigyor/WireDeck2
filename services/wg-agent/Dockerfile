FROM golang:1.26.2-alpine3.23 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pkg ./pkg
COPY services/wg-agent ./services/wg-agent
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/wg-agent ./services/wg-agent

FROM alpine:3.23
RUN apk add --no-cache wireguard-tools iproute2 iptables ca-certificates
COPY --from=builder /out/wg-agent /wg-agent
EXPOSE 51820/udp 9100/tcp
ENTRYPOINT ["/wg-agent"]
