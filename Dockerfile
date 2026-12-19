# syntax=docker/dockerfile:1
# Imagem única do Batedor: o mesmo binário sobe como web, worker ou proxy-docker.

FROM golang:1.27-bookworm AS construcao
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSAO=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X batedor/internal/versao.Versao=${VERSAO}" \
      -o /out/batedor ./cmd/batedor

FROM alpine:3.23
RUN apk add --no-cache ca-certificates git tzdata \
 && addgroup -S -g 1000 batedor && adduser -S -D -H -u 1000 -G batedor batedor
COPY --from=construcao /out/batedor /usr/local/bin/batedor
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/batedor"]
CMD ["ajuda"]
