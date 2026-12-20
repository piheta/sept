# The node, see "Run a node" in README.md. The app isn't in here.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/node cmd/node
COPY internal internal
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
	go build -trimpath -ldflags="-w -s -X main.version=$VERSION" -o /out/sept-node ./cmd/node
RUN mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.title="Sept node" \
	org.opencontainers.image.description="Connects the members of Sept servers: passes on encrypted messages, files and calls" \
	org.opencontainers.image.source="https://github.com/piheta/sept" \
	org.opencontainers.image.licenses="GPL-3.0-only"
COPY --from=build /out/sept-node /usr/local/bin/sept-node
COPY --from=build --chown=nonroot:nonroot --chmod=700 /out/data /data
ENV SEPT_NODE_DATA=/data SEPT_NODE_OWN_CERT=true
VOLUME /data
EXPOSE 7378/tcp 7378/udp 7379/tcp
ENTRYPOINT ["sept-node"]
