FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./cmd

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata chromium font-noto \
 && addgroup -S app && adduser -S app -G app
WORKDIR /app
COPY --from=build /out/server ./server
COPY --from=build /src/web ./web
RUN mkdir -p /app/uploads \
 && chown -R app:app /app/uploads /app/web/static/uploads
ENV GIN_MODE=release PORT=8080
USER app
EXPOSE 8080
CMD ["./server"]