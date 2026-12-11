FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS builder
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/xerlint ./cmd/xerlint

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/dnoe/xerlint"
LABEL org.opencontainers.image.description="Primavera P6 .xer linter, POBS cleaner, DCMA 14-point auditor & PII redactor MCP server."
LABEL io.modelcontextprotocol.server.name="io.github.dnoe/xerlint"
COPY --from=builder /out/xerlint /usr/local/bin/xerlint
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/xerlint", "mcp"]
