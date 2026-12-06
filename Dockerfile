# Run Stockroom on a server: docker compose up -d
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=docker
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /stockroom .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 1000 stockroom && mkdir /data && chown stockroom /data
COPY --from=build /stockroom /usr/local/bin/stockroom
USER stockroom
VOLUME /data
EXPOSE 8080
ENV STOCKROOM_DATA=/data STOCKROOM_ADDR=:8080 STOCKROOM_NO_BROWSER=1
ENTRYPOINT ["stockroom"]
