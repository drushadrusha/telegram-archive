FROM node:24-bookworm-slim AS ui
WORKDIR /web
COPY web/package*.json ./
RUN npm ci
COPY web .
RUN npx tsc --noEmit && npx vite build

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go bot_*.png emoji-keywords.tsv ./
RUN --mount=type=cache,target=/root/.cache/go-build GOMEMLIMIT=2600MiB GOMAXPROCS=2 go build -gcflags="github.com/gotd/td/tg=-N -l -dwarf=false" -tags sqlite_fts5 -o /server .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /server .
COPY --from=ui /web/dist web/dist
COPY examples examples
EXPOSE 8080
ENTRYPOINT ["./server"]
