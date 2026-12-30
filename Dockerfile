# ---- 构建 WebUI ----
FROM node:24-alpine AS web
RUN corepack enable
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml web/.npmrc ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# ---- 构建 Go 二进制（内嵌前端）----
FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/frpc-panel .

# ---- 运行镜像 ----
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 app
WORKDIR /app
COPY --from=go /out/frpc-panel /app/frpc-panel
RUN mkdir -p /app/bin /app/data && chown -R app:app /app
ENV PORT=15656
VOLUME ["/app/data"]
EXPOSE 15656
USER app
ENTRYPOINT ["/app/frpc-panel"]
