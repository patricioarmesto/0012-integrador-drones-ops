# Una sola imagen con los cuatro binarios; el compose elige cuál corre cada
# servicio. Que compartan imagen no los acopla: no se importan entre sí.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /out/ ./cmd/...

FROM alpine:3.20
COPY --from=build /out/ /usr/local/bin/
USER nobody
