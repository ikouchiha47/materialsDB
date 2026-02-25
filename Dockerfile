FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache sqlite
COPY --from=builder /server /server
COPY web/ /web/
COPY migrations/migrate_add_id.sql /migrations/migrate_add_id.sql
COPY test_materials.db /seed/materials.db
COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
ENV DB_PATH=/data/materials.db
ENV TEMPLATE_DIR=/web/templates
EXPOSE 8080
CMD ["/entrypoint.sh"]
