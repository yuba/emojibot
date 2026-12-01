FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /emojibot .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 bot && mkdir /data && chown bot /data
USER bot
ENV DATA_DIR=/data
VOLUME /data
COPY --from=build /emojibot /usr/local/bin/emojibot
ENTRYPOINT ["emojibot"]
