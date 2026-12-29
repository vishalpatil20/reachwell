FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/reachwell ./cmd/reachwell

FROM alpine:3.20
RUN apk add --no-cache ffmpeg fontconfig ttf-dejavu
COPY --from=build /out/reachwell /usr/local/bin/reachwell
ENTRYPOINT ["reachwell"]
