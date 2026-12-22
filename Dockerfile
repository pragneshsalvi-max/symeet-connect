FROM golang:1.23-alpine AS build
WORKDIR /src
RUN apk add --no-cache gcc musl-dev
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/symeet ./cmd/server

FROM alpine:3.21
WORKDIR /app
RUN apk add --no-cache ca-certificates
COPY --from=build /out/symeet /app/symeet
COPY web /app/web
RUN mkdir -p /app/data
ENV PORT=8080 DATABASE_PATH=/app/data/symeet.db
EXPOSE 8080
CMD ["/app/symeet"]
