# 一次构建产出 server 与 worker 两个二进制。
FROM golang:1.23-alpine AS builder

WORKDIR /src
# 依赖先拷贝，让这一层能被缓存（改代码不必重新下载依赖）。
COPY go.mod go.sum ./
RUN go env -w GOPROXY=https://goproxy.cn,direct && go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker

FROM alpine:3.20
# ca-certificates：回传/跳转可能走 HTTPS；tzdata：报表按本地时区分天。
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 adx

WORKDIR /app
COPY --from=builder /out/server /app/server
COPY --from=builder /out/worker /app/worker

USER adx
EXPOSE 8080 9090
ENTRYPOINT ["/app/server"]
