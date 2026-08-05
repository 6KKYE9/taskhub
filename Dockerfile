# 多阶段构建：仅标准库 + 纯 Go SQLite，无需 CGO
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/taskhub .

FROM alpine:3.20
WORKDIR /app
COPY --from=build /out/taskhub /app/taskhub
COPY --from=build /src/web /app/web
EXPOSE 8080
CMD ["/app/taskhub", "-addr", ":8080", "-db", "/app/taskhub.db"]
