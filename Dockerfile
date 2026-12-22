FROM debian:bookworm-slim AS speech
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ make curl ca-certificates
WORKDIR /src
RUN curl -fsSL --retry 3 https://codeload.github.com/ggml-org/whisper.cpp/tar.gz/refs/tags/v1.9.6 -o src.tgz && \
    echo '7ab15dc88022d2425ad94dcffd8abbf1b6d7018089b4e48d6b40780738e0b445  src.tgz' | sha256sum -c - && tar xf src.tgz --strip-components=1
RUN cmake -B build -DCMAKE_BUILD_TYPE=Release -DGGML_NATIVE=OFF -DBUILD_SHARED_LIBS=OFF -DWHISPER_BUILD_TESTS=OFF -DGGML_OPENMP=OFF && cmake --build build --target whisper-cli -j2
RUN curl -fsSL --retry 3 'https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small-q5_1.bin?download=true' -o model.bin && \
    echo 'ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb  model.bin' | sha256sum -c -

FROM node:24-bookworm-slim AS ui
WORKDIR /web
COPY web/package*.json ./
RUN npm ci --legacy-peer-deps
COPY web .
RUN npx tsc --noEmit && npx vite build

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN --mount=type=cache,target=/root/.cache/go-build GOMEMLIMIT=2600MiB GOMAXPROCS=2 go build -gcflags="github.com/gotd/td/tg=-N -l -dwarf=false" -tags sqlite_fts5 -o /server .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=speech /src/build/bin/whisper-cli /usr/local/bin/whisper-cli
COPY --from=speech /src/model.bin /src/LICENSE /app/whisper/
COPY --from=build /server .
COPY --from=ui /web/dist web/dist
COPY examples examples
EXPOSE 8080
ENTRYPOINT ["./server"]
