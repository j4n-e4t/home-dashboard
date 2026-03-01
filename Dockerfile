FROM golang:1.24 AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY db ./db
COPY internal ./internal
COPY static ./static
COPY templates ./templates

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/server ./cmd/server

FROM debian:bookworm-slim

WORKDIR /app

COPY --from=build /out/server ./server
COPY db ./db
COPY static ./static
COPY templates ./templates

ENV PORT=8080

RUN mkdir -p /app/var

EXPOSE 8080

CMD ["./server"]
