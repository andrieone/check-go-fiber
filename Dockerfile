# ---- build stage: compile a static binary ----
FROM golang:1.25-alpine AS build
WORKDIR /src

# Download dependencies first so this layer is cached between code changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/server

# ---- run stage: small image with only the binary ----
FROM alpine:3.21
RUN adduser -D -u 10001 app
USER app
COPY --from=build /out/api /usr/local/bin/api

EXPOSE 8080
ENTRYPOINT ["api"]
