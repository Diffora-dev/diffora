# diffora serve for one person on their own machine. See docs/self-hosting.md.

FROM golang:1-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Built as packaging/build.sh builds the Linux release: tree-sitter needs cgo,
# linked statically.
RUN CGO_ENABLED=1 go build -trimpath -tags netgo,osusergo \
      -ldflags "-s -w -linkmode external -extldflags -static" -o /out/diffora ./cmd/diffora

FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends git gh ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 # git clones private repos with the gh login, which is GH_TOKEN.
 && git config --system credential.https://github.com.helper '!gh auth git-credential' \
 && useradd -m diffora \
 && mkdir /cache && chown diffora /cache
COPY --from=build /out/diffora /usr/local/bin/diffora
USER diffora
EXPOSE 8080
# 0.0.0.0 so Docker's port mapping reaches serve; its Host check still answers
# only localhost and 127.0.0.1.
ENTRYPOINT ["diffora", "serve", "-private", "-addr", "0.0.0.0:8080", "-cache", "/cache"]
