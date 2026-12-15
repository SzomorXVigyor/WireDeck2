FROM golang:1.26.11-alpine3.23 AS build
WORKDIR /src
COPY go.mod *.go ./
RUN go test ./... && CGO_ENABLED=0 go build -ldflags="-s -w" -o /modbus-sim .

FROM alpine:3.23
RUN apk add --no-cache wireguard-tools iptables
COPY --from=build /modbus-sim /usr/local/bin/modbus-sim
COPY entrypoint.sh /entrypoint.sh
EXPOSE 502
ENTRYPOINT ["/entrypoint.sh"]
