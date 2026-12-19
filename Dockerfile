# The server and the page are built on the host first (make build); the image only adds aria2
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends aria2 ca-certificates tzdata
COPY bin/downloads /usr/local/bin/downloads
VOLUME /config
ENTRYPOINT ["/usr/local/bin/downloads"]
