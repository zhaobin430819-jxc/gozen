FROM golang:1.27.5 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY Makefile ./
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 make build VERSION="$VERSION" COMMIT="$COMMIT"

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=builder /src/bin/ ./bin/
COPY configs/ ./configs/
ENV GIN_MODE=release
USER nonroot:nonroot
CMD ["/app/bin/web_bff","serve","--env","prod"]
