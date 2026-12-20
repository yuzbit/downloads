# The page, then the server with the page inside, then a small image with aria2.
# VERSION is the release (0.1.0); without it the app is "dev" and does not talk to the release center
FROM --platform=$BUILDPLATFORM node:22-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npx tsc -b && npx vite build

FROM --platform=$BUILDPLATFORM golang:1.27 AS server
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod ./
COPY *.go ./
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /downloads .

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends aria2 ca-certificates tzdata && rm -rf /var/lib/apt/lists/*
COPY --from=server /downloads /usr/local/bin/downloads
VOLUME /config
ENTRYPOINT ["/usr/local/bin/downloads"]
