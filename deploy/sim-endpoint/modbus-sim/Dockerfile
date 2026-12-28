FROM golang:1.26.12-alpine3.25 AS build
WORKDIR /src
COPY go.mod *.go ./
RUN go test ./... && CGO_ENABLED=0 go build -ldflags="-s -w" -o /modbus-sim .

FROM alpine:3.25
RUN apk add --no-cache wireguard-tools iptables
COPY --from=build /modbus-sim /usr/local/bin/modbus-sim
COPY entrypoint.sh /entrypoint.sh
EXPOSE 502
ENTRYPOINT ["/entrypoint.sh"]
