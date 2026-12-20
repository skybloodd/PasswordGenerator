FROM golang:1.25.5-bookworm AS build
WORKDIR /src
ARG REVISION=development
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.revision=${REVISION}" -o /out/bot ./cmd/bot
FROM debian:bookworm-slim
ARG REVISION=development
LABEL org.opencontainers.image.revision=$REVISION
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* && mkdir -p /app/data && chown -R 10001:10001 /app
WORKDIR /app
COPY --from=build /out/bot /app/bot
COPY config/policy.json /app/config/policy.json
USER 10001:10001
ENTRYPOINT ["/app/bot"]
