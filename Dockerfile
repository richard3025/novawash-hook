# 多阶段构建：编译静态二进制 + 极简运行镜像（linux/amd64、linux/arm64）
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod logo.png main.go rotate.go scan.go logpage.go cd2.go baseline.go cpustat.go logo.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/novawash-hook .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata su-exec
ENV TZ=Asia/Shanghai
COPY --from=build /out/novawash-hook /usr/local/bin/novawash-hook
COPY docker-entrypoint.sh /docker-entrypoint.sh
RUN chmod +x /usr/local/bin/novawash-hook /docker-entrypoint.sh
EXPOSE 8890
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD wget -qO- http://127.0.0.1:8890/healthz || exit 1
ENTRYPOINT ["/docker-entrypoint.sh"]
