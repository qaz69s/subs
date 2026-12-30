# clash-sub · 自托管 Clash (Mihomo) 订阅管理

单个二进制 / 单个容器，节点、订阅、模板都存在 SQLite 里，**订阅内容在请求时动态生成**，磁盘上除数据库外不存放任何订阅文件。管理后台为 Vue 3 单页应用，已嵌入二进制，不依赖任何外部 CDN、字体或统计服务。

- 后端：Go 1.26 + net/http（chi 路由），分层 handler / service / store / parser / generator
- 数据库：SQLite（`modernc.org/sqlite`，纯 Go，`CGO_ENABLED=0` 静态编译），WAL 模式，手写版本号迁移
- YAML：`gopkg.in/yaml.v3` 结构化生成（禁止字符串拼接），与模板合并
- 前端：Vue 3 + Vite + Tailwind CSS v4，CodeMirror 6，本地打包 Inter / JetBrains Mono 字体
- 内存：空闲约 20–30 MB，500 节点压测峰值约 55 MB

---

## 目录

1. [功能](#功能)
   - [支持的节点类型](#支持的节点类型)
2. [10 分钟部署（Docker Compose）](#10-分钟部署docker-compose)
3. [方式二：systemd + Caddy](#方式二systemd--caddy)
4. [配置项](#配置项)
5. [使用说明](#使用说明)
6. [升级](#升级)
7. [备份与恢复](#备份与恢复)
8. [安全设计](#安全设计)
9. [API](#api)
10. [目录结构](#目录结构)
11. [开发与测试](#开发与测试)
12. [未说明事项的决定](#未说明事项的决定)
13. [已知限制](#已知限制)
14. [更新记录](#更新记录)

---

## 功能

- **节点**：支持 Mihomo v1.19.x 的**全部 24 种出站代理类型**（见下表）；增删改查、启用/禁用、排序、标签分组；批量导入分享链接（17 种类型有链接格式）或直接粘贴 Clash/Mihomo YAML（`proxies:` 列表，全部类型），**逐行报告失败的行号与原因**；YAML 中未建模的字段原样保留（通用透传，不丢任何选项）；每个节点可用表单（JSON 参数）或**完整 YAML 编辑器**编辑；名称重复自动追加序号；按名称自动识别地区标签（HK/JP/SG/US/TW/… 共 34 个地区）；**真实延迟测试**（与 Mihomo `url-test` 相同：用 Mihomo 内核建立出站，经节点请求测试 URL 计时，UDP/QUIC 协议同样可测）。
- **远程订阅**：从订阅 URL 导入/定时同步，支持 base64 与 Clash YAML；带 SSRF 防护、超时与大小上限；按名称增量更新，保留节点 ID、启用状态、标签与排序。
- **订阅**：每人/每设备一个订阅；32 字节随机 token（43 字符）；可见节点范围（全部 / 按分组 / 手动勾选）；到期时间；流量（仅展示）；启用开关；绑定模板；**默认输出格式**（自动识别 / Clash·Mihomo / 普通订阅 base64）；一键重置链接；卡片上分别给出“Clash 订阅”和“普通订阅”两条链接，各自可复制、显示二维码，Clash 链接另有 `clash://install-config` 一键导入。
- **订阅生成** `GET /s/<token>`：按 `?target=` / `?flag=` / 订阅的默认格式 / UA 输出 Mihomo YAML 或 base64；完整的 `Subscription-Userinfo` 等响应头；内存缓存，任何数据变化立即失效。
- **模板**：内置 3 个（精简分流 / 全局代理 / 国内直连 + 国外代理）；占位符 `{{ALL}}`、`{{REGION:XX}}`、`{{FILTER:regex}}`；编辑器语法高亮、实时校验（定位行号）、使用任一订阅实时预览。
- **仪表盘**：节点/订阅数、近 24 小时拉取次数与小时柱状图、最近访问、到期提醒。
- **设置**：站点名称、订阅域名、客户端更新间隔、日志保留条数、同步间隔、修改密码、JSON 导出/导入。
- **界面**：浅色/深色（默认跟随系统，可切换并记忆），简体中文（文案集中在 `web/src/i18n/zh-CN.js`），320px–4K 无横向滚动，键盘可操作，WCAG AA 对比度。

### 支持的节点类型

类型列表以 Mihomo v1.19.33 源码 `adapter/parser.go` 为准（并对照 wiki.metacubex.one 的 proxies 文档）。`direct`、`dns`、`reject`、`rematch` 是路由动作而非代理，导入时逐条报告“路由动作类型，已跳过”。

| 类型（`type`） | 显示名 | 分享链接导入 | base64 订阅输出 | 备注 |
|---|---|---|---|---|
| `vmess` | VMess | `vmess://`（v2rayN base64 JSON / Xray 标准 URI） | ✓ | ws/grpc/h2/http/xhttp/httpupgrade、TLS |
| `vless` | VLESS | `vless://` | ✓ | Reality、vision flow；链接仅 `encryption=none` |
| `trojan` | Trojan | `trojan://` | ✓ | ws/grpc |
| `ss` | Shadowsocks | `ss://`（SIP002 / 旧格式 / SS2022） | ✓ | 链接插件：obfs、v2ray-plugin；YAML 支持全部插件（shadow-tls/restls/gost/kcptun…）与 sing-shadowsocks2 全部加密方式 |
| `ssr` | ShadowsocksR | `ssr://base64(host:port:protocol:method:obfs:base64(pass)/?obfsparam=&protoparam=&remarks=)` | ✓ | 仅流加密 / none |
| `hysteria` | Hysteria (v1) | `hysteria://host:port?protocol=&auth=&peer=&insecure=&upmbps=&downmbps=&alpn=&obfs=xplus&obfsParam=&mport=`（官方 v1 URI） | ✓ | 端口跳跃 |
| `hysteria2` | Hysteria2 | `hysteria2://` / `hy2://` | ✓ | 端口跳跃、salamander |
| `tuic` | TUIC | `tuic://` | ✓ | v5（uuid:password）/ v4（token） |
| `juicity` | Juicity | `juicity://uuid:password@host:port?congestion_control=&sni=&allow_insecure=&pinned_certchain_sha256=` | ✓ | **Mihomo 不支持**：只出现在 Stash YAML 与普通订阅（base64，供 dae 等），Mihomo YAML 中自动略过；无法测速 |
| `tsubasa` | tsubasa | `tsubasa://<URL 编码的密码>@host:port[,host2:port2]?obfs=tls&ipv6=1&look=quic&sni=&paths=&fec=#名称`（IPv6 地址加方括号；参数见 qaz69s/dae `component/outbound/tsubasa/link.go`） | ✓ | **仅 dae（qaz69s/dae 的 tsubasa 分支）支持**：只出现在普通订阅（base64），Mihomo 与 Stash YAML 中自动略过；无法测速。所有查询参数（含未知的，如 `ipv6=1`）逐项保存为节点参数、原样写回；多个服务器时第一个为 server/port，其余存于 `extra-servers` |
| `tidal` | 潮汐 Tidal | `tidal://<URL 编码的密码>@host:port?sni=&pin=&mode=&cc=&pktfec=#名称`（IPv6 地址加方括号；参数见 qaz69s/Tidal 与 qaz69s/dae `component/outbound/tidal`） | ✓ | **仅 dae（qaz69s/dae 的 tidal 分支）支持**：只出现在普通订阅（base64），Mihomo 与 Stash YAML 中自动略过；无法测速。所有查询参数（含未知的）逐项保存为节点参数、原样写回 |
| `anytls` | AnyTLS | `anytls://password@host[:port]/?sni=&insecure=1`（anytls-go `docs/uri_scheme.md`，缺省端口 443；另接受 `fp`、`alpn`） | ✓ | |
| `socks5` | SOCKS5 | `socks5://user:pass@host:port`、`socks5h://`、`socks://base64(user:pass)@host:port`（v2rayN）、`socks://base64(user:pass@host:port)`（旧式）；`?tls=1` | ✓（输出为 v2rayN 的 `socks://`） | 缺省端口 1080 |
| `http` | HTTP(S) | `http://user:pass@host:port`、`https://…?sni=&insecure=1` | ✓ | 必须写明端口且不能带路径，避免把普通网址当成代理 |
| `snell` | Snell | `snell://psk@host:port?version=&obfs=http\|tls&obfs-host=&reuse=1` | ✗ | **无公认链接标准**，此为本项目约定，只用于导入；obfs 的 shadow-tls/restls/jls 仅 YAML |
| `wireguard` | WireGuard | `wireguard://<私钥>@host:port?publickey=&address=&reserved=&mtu=&presharedkey=&allowedips=&keepalive=`（v2rayN / NekoBox）、`wg://host:port?pk=&peer_pk=&local_address=&pre_shared_key=`（Hiddify） | ✓（单 peer） | AmneziaWG：YAML `amnezia-wg-option` 全字段；链接中 `jc/jmin/jmax/s1-s4/h1-h4/i1-i5/j1-j3/itime/version` 为非标准扩展；多 peer（`peers:`）仅 YAML |
| `mieru` | Mieru | `mierus://user:pass@host?port=&protocol=&multiplexing=&handshake-mode=&traffic-pattern=&profile=`（mieru 官方“简单分享链接”） | ✓ | 多组 port/protocol 只取第一组；`port` 可为范围（→ `port-range`）；`mieru://`（protobuf）不支持 |
| `ssh` | SSH | `ssh://user[:pass]@host[:22]?private-key=&private-key-passphrase=&host-key=&host-key-algorithms=` | ✗ | **无代理分享标准**，此为本项目约定，只用于导入 |
| `sudoku` | Sudoku | `sudoku://base64url(JSON)`（SUDOKU-ASCII/sudoku 短链接，字段 h/p/k/a/e/x/t/ts/hd/hm/ht/hh/hx/hy） | ✓ | 填充按参考客户端取 5/15 |
| `trusttunnel` | TrustTunnel | `tt://?base64url(TLV)`（TrustTunnel `DEEP_LINK.md` v2） | ✓ | 证书 DER↔PEM；`anti_dpi`、`client_random_*`、`dns_upstreams`、`has_ipv6` 在 Mihomo 无对应项，导入时忽略；仅含订阅地址的链接会被拒绝 |
| `shadowquic` | ShadowQUIC | — | ✗ | 仅 YAML |
| `masque` | MASQUE | — | ✗ | 仅 YAML（usque 生成） |
| `gost-relay` | GOST Relay | — | ✗ | 仅 YAML（Mihomo 源码支持，wiki 未列） |
| `openvpn` | OpenVPN | — | ✗ | 仅 YAML（`.ovpn` 文件不是分享链接） |
| `tailscale` | Tailscale | — | ✗ | 仅 YAML；无 server/port |
| `zerotier` | ZeroTier | — | ✗ | 仅 YAML；无 server/port |
| `easytier` | EasyTier | — | ✗ | 仅 YAML；无 server/port |

- **YAML 导入**（节点 → 导入，粘贴 `proxies:` 文档或裸列表；远程订阅源同理）：所有类型、所有字段原样保留，包括本项目未建模的未来字段；失败的条目报告其在 YAML 中的行号。
- **YAML 生成**：节点字段结构化拷贝到 `proxies`；`tailscale`/`zerotier`/`easytier`、使用 `peers` 的 WireGuard、使用 `port-range` 的 mieru 不输出顶层 `server`/`port`。
- **base64 输出**：只包含上表“base64 订阅输出”为 ✓ 的类型；没有通用链接格式的类型（以及 snell / ssh 这类仅本项目约定的格式、多 peer WireGuard）静默跳过，YAML 输出不受影响。
- **校验**：只拦截 Mihomo 自身也会拒绝的问题（缺少密码/密钥、未知加密方式、WireGuard 缺本地地址、mieru 的 port 与 port-range 同时出现……），其余字段不做二次映射。

---

## 10 分钟部署（Docker Compose）

前提：一台 Linux VPS，域名 `sub.example.com` 的 A/AAAA 记录已指向它，80/443 端口开放。

```bash
# 1. 安装 Docker（已安装可跳过）
curl -fsSL https://get.docker.com | sh

# 2. 获取源码
mkdir -p /opt/clash-sub && cd /opt/clash-sub
tar xzf clash-sub-src.tar.gz --strip-components=1     # 或 git clone

# 3. 配置
cp .env.example .env
sed -i "s|^SESSION_SECRET=.*|SESSION_SECRET=$(openssl rand -hex 32)|" .env
vim .env          # 修改 ADMIN_PASS（≥8 位，不能是 change-me）、PUBLIC_BASE_URL
vim Caddyfile     # 把 sub.example.com 改成你的域名

# 4. 数据目录（容器内以 uid 65532 运行）
mkdir -p data && chown 65532:65532 data

# 5. 启动（首次会构建镜像，约 2–4 分钟）
docker compose up -d --build
docker compose logs -f clash-sub      # 看到 "listening" 即成功
```

打开 `https://sub.example.com`，用 `.env` 里的账号登录。Caddy 会自动申请并续期证书。

> compose 中应用与 Caddy 都使用 `network_mode: host`：应用只监听 `127.0.0.1:8080`，公网只暴露 Caddy 的 80/443。如果宿主机已经运行了 Caddy，删除 compose 里的 `caddy` 服务，把 `Caddyfile` 的站点块合并到你的配置即可。

---

## 方式二：systemd + Caddy

使用预编译的静态二进制（`clash-sub-linux-amd64` / `clash-sub-linux-arm64`）：

```bash
# 1. 二进制
install -m 0755 clash-sub-linux-amd64 /usr/local/bin/clash-sub

# 2. 运行用户（无登录 shell、无家目录）
useradd --system --no-create-home --shell /usr/sbin/nologin clash-sub

# 3. 配置
install -d -m 0750 /etc/clash-sub
install -m 0600 deploy/clash-sub.env.example /etc/clash-sub/clash-sub.env
sed -i "s|^SESSION_SECRET=.*|SESSION_SECRET=$(openssl rand -hex 32)|" /etc/clash-sub/clash-sub.env
vim /etc/clash-sub/clash-sub.env       # ADMIN_PASS、PUBLIC_BASE_URL

# 4. systemd（数据目录 /var/lib/clash-sub 由 StateDirectory 自动创建）
install -m 0644 deploy/clash-sub.service /etc/systemd/system/clash-sub.service
systemctl daemon-reload
systemctl enable --now clash-sub
journalctl -u clash-sub -f

# 5. Caddy（Debian/Ubuntu）
apt install -y caddy
cp Caddyfile /etc/caddy/Caddyfile && vim /etc/caddy/Caddyfile   # 改域名
systemctl reload caddy
```

`deploy/clash-sub.service` 已做加固：非 root 用户、`ProtectSystem=strict`、`ProtectHome`、`PrivateTmp`、`PrivateDevices`、`NoNewPrivileges`、`MemoryDenyWriteExecute`、系统调用过滤、清空 Capability、`MemoryMax=256M` 等（`systemd-analyze security` 评分 1.2 OK）。

### Caddyfile 说明

```caddy
sub.example.com {
    encode zstd gzip
    header {
        Strict-Transport-Security "max-age=31536000; includeSubDomains"
        X-Content-Type-Options nosniff
        X-Frame-Options DENY
        Referrer-Policy no-referrer
        X-Robots-Tag "noindex, nofollow, noarchive"
        -Server
    }
    @sub path /s/*
    header @sub Cache-Control "no-store"
    reverse_proxy 127.0.0.1:8080 {
        header_up X-Real-IP {remote_host}
    }
}
```

- Caddy 自动 HTTPS；`header_up X-Real-IP {remote_host}` 把真实客户端 IP 传给应用（用于访问日志与限速）。
- 应用**只信任来自本机（127.0.0.1/::1）的** `X-Real-IP` / `X-Forwarded-For` / `X-Forwarded-Proto`；其他来源的这些头会被忽略。
- 应用自身也会输出全部安全响应头（CSP、nosniff、DENY、no-referrer、noindex），Caddy 再加一层不冲突。

---

## 配置项

| 变量 | 默认值 | 说明 |
|---|---|---|
| `APP_LISTEN` | `127.0.0.1:8080` | 监听地址，应保持本机回环 |
| `APP_DATA_DIR` | `./data` | 数据目录，内含 `app.db`（及 WAL 的 `-wal`/`-shm`） |
| `ADMIN_USER` | `admin` | **首次启动**创建的管理员用户名 |
| `ADMIN_PASS` | — | **首次启动**必填，≥8 位，不能是 `change-me` |
| `PUBLIC_BASE_URL` | — | 订阅链接前缀，如 `https://sub.example.com`；后台“设置”中填写的值优先 |
| `SESSION_SECRET` | 自动生成 | ≥32 字符，用于对会话 ID 做 HMAC；未设置时随机生成并保存到数据库 |
| `TZ` | — | 时区（二进制已内置时区数据） |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `LOG_FORMAT` | `json` | `json` / `text`（结构化日志） |
| `TRUSTED_PROXIES` | `127.0.0.1/8,::1/128` | 信任哪些反代的转发头 |
| `COOKIE_SECURE` | `auto` | `auto`：HTTPS 请求或 `PUBLIC_BASE_URL` 为 https 时加 `Secure`；`true`/`false` 强制 |
| `GOMEMLIMIT` | `64MiB` | Go 软内存上限（未设置时程序内置 64 MiB） |
| `LATENCY_TEST_URL` | `https://www.gstatic.com/generate_204` | 延迟测试经节点请求的 URL（http/https） |
| `LATENCY_TIMEOUT_MS` | `5000` | 单个节点测试超时，500–20000 |
| `LATENCY_UNIFIED_DELAY` | `false` | 同 Mihomo `unified-delay`：`true` 时先预热一次再计时，排除握手耗时 |

命令行：

```bash
clash-sub -version
clash-sub -reset-admin            # 用当前 ADMIN_USER/ADMIN_PASS 重置管理员并注销所有会话（忘记密码时）
clash-sub -backup /path/x.db      # 在线生成一致性数据库快照（VACUUM INTO）
clash-sub -healthcheck            # 供 Docker HEALTHCHECK 使用
```

---

## 使用说明

1. **节点 → 导入**：粘贴分享链接（每行一条）、base64 订阅内容，或 Clash/Mihomo YAML（`proxies:` 列表）。失败的行会列出“第 N 行：原因”，成功的行照常导入。地区标签根据名称自动添加。
   **节点 → 编辑**：“表单”页签按类型填写服务器、端口与 JSON 参数；“YAML”页签直接编辑完整的 Mihomo 节点配置（任何类型、任何字段），保存时校验并给出行号。
2. **节点 → 远程订阅**：添加机场订阅地址，点“立即同步”；之后按“设置 → 同步间隔”自动同步。
3. **订阅 → 新建订阅**：选择模板、**默认格式**、可见节点范围、到期时间、流量（仅显示）。
4. 卡片上有两条链接：**Clash 订阅**（`/s/<token>?target=clash`，用于 Clash Verge / Mihomo Party / Stash，可点“一键导入”）和**普通订阅**（`/s/<token>?target=base64`，用于 v2rayN / Shadowrocket / NekoBox 等），各自可复制或显示二维码。普通订阅会跳过仅支持 YAML 的类型（见“支持的节点类型”）。
5. **模板**：内置模板只读，点“复制”后可编辑。

### 订阅输出格式

按下表**从上到下**取第一个命中的规则：

| 优先级 | 条件 | 输出 |
|---|---|---|
| 1 | `?target=clash`（或 `mihomo`/`meta`/`yaml`） | Mihomo YAML |
| 1 | `?target=base64`（或 `v2ray`/`links`） | base64 分享链接列表 |
| 1 | `?target=singbox` | `501`（接口已预留，尚未实现） |
| 1 | `?target=` 其他值 | `400` |
| 2 | `?flag=xxx` | 按客户端名判断（同第 4 行 UA 规则） |
| 3 | 订阅的“默认格式”为 Clash·Mihomo / 普通订阅 base64（`default_format` = `clash` / `base64`） | Mihomo YAML / base64，**无视 UA** |
| 4 | 默认格式为“自动识别”（`auto`，默认值）时看 UA：含 clash / mihomo / stash / verge / nyanpasu / meta / flclash | Mihomo YAML |
| 4 | UA 含 v2ray / shadowrocket / quantumult / surge / loon / nekobox… | base64 |
| 4 | UA 含 sing-box、SFA、SFI… | `501` |
| 5 | 其他（浏览器、curl 等） | Mihomo YAML |

- 后台卡片上的两条链接都带 `?target=`，因此**不受默认格式影响**；默认格式只作用于不带 `?target=`/`?flag=` 的旧式链接 `/s/<token>`（例如已经发给只认 base64 的客户端、又无法改链接的情况）。
- 缓存按（订阅, 最终格式）分别保存，同一订阅的 YAML 与 base64 互不干扰。
- 过期 / 禁用的处理与格式无关（见下）。

响应头：`Content-Type: text/yaml; charset=utf-8`、`Content-Disposition: attachment; filename*=UTF-8''<订阅名>.yaml`、`Profile-Update-Interval`、`Subscription-Userinfo: upload=0; download=<已用>; total=<上限>; expire=<unix>`（有数据才返回）、`Cache-Control: no-store`。

- token 无效 / 订阅被禁用：统一返回 `404`（不泄露存在性）。
- 已过期：返回 `200` 和一个“空配置”：没有任何节点，只有名为“⚠️ 订阅已过期”的分组（DIRECT），并带 `expire` 让客户端显示已过期。

### 模板占位符

占位符写在 `proxy-groups[].proxies` 列表中，作为**完整的一项**：

```yaml
proxy-groups:
  - name: 🚀 节点选择
    type: select
    proxies: [♻️ 自动选择, 🇭🇰 香港, "{{ALL}}", DIRECT]
  - name: 🇭🇰 香港
    type: url-test
    url: https://www.gstatic.com/generate_204
    interval: 300
    proxies: ["{{REGION:HK}}"]          # 多个地区：{{REGION:HK,TW}}
  - name: IPLC
    type: select
    proxies: ["{{FILTER:(?i)iplc}}"]    # Go RE2 正则，匹配节点名
```

- `{{ALL}}`：订阅可见的全部启用节点；`{{REGION:XX}}`：节点标签等于 XX（不区分大小写），或节点名命中内置地区关键词；`{{FILTER:regex}}`：节点名匹配正则。
- 展开结果去重；**展开后为空的分组会被删除**，并从其他分组的引用中移除；若该分组被 `rules` 引用，则改为只含 `DIRECT`，保证配置始终有效。
- 模板里的 `proxies:` 会被订阅节点整体替换；生成的 `proxies` 放在 `proxy-groups` 之前。

---

## 升级

**后台一键更新（systemd 部署，1.9.0 起）**

程序从 GitHub Releases（默认 `qaz69s/subs`）检查新版本。网页服务本身是受限运行的，不能改写 `/usr/local/bin`，所以由一个 root 的小服务负责安装。每台机器只需执行一次：

```bash
sudo /usr/local/bin/clash-sub -install-updater
```

之后在「设置 → 版本与更新」点「检查更新」「一键更新」：

1. 网页服务下载本平台的程序（`clash-sub-linux-amd64` / `-arm64`），按 `SHA256SUMS` 校验，并备份数据库为 `backup-before-<版本>.db`；
2. `clash-sub-update.path` 发现 `<数据目录>/update/ready.json`，触发 `clash-sub-update.service`（root）；
3. root 服务自己再从 GitHub 取一次 `SHA256SUMS` 复核（仓库和 Token 只读 root 的环境文件，不信任网页服务提供的内容），备份当前程序为 `clash-sub.<旧版本>.bak`，替换并重启；
4. 新版本 15 秒内没有稳定运行，就自动换回旧程序、恢复更新前的数据库并重启。

私有仓库需要在 `/etc/clash-sub/clash-sub.env` 里加 `UPDATE_GITHUB_TOKEN=`（只读 Token），改仓库用 `UPDATE_REPO=owner/name`。

发版：推送 `v*` 标签，GitHub Actions 会构建 amd64/arm64 并生成 Release。

**Docker Compose**

```bash
cd /opt/clash-sub
clash_backup=$(date +%F); docker compose exec clash-sub /app/clash-sub -backup /data/backup-$clash_backup.db   # 先备份
tar xzf clash-sub-src-新版本.tar.gz --strip-components=1     # 或 git pull
docker compose up -d --build
```

**systemd**

```bash
sudo -u clash-sub env APP_DATA_DIR=/var/lib/clash-sub clash-sub -backup /var/lib/clash-sub/backup-$(date +%F).db
install -m 0755 clash-sub-linux-amd64 /usr/local/bin/clash-sub
systemctl restart clash-sub
```

数据库迁移在启动时自动执行（只追加，不会 `DROP`）。1.2.0 新增迁移 2（`subs.default_format`，已有订阅为 `auto`，行为与旧版完全相同）。如果数据库版本比程序新（降级），程序会拒绝启动以保护数据。

---

## 备份与恢复

所有数据都在一个 SQLite 文件里：Docker 为 `./data/app.db`（容器内 `/data/app.db`），systemd 为 `/var/lib/clash-sub/app.db`。

**备份**（任选其一）

```bash
# A. 在线一致性快照（推荐，无需停机）
docker compose exec clash-sub /app/clash-sub -backup /data/backup.db && cp data/backup.db ~/

# B. 停机后直接复制
docker compose stop clash-sub && cp data/app.db ~/app.db.bak && docker compose start clash-sub

# C. 后台“设置 → 导出备份”，得到 JSON（含节点、订阅及 token、模板、远程订阅源、设置；不含管理员密码）
```

> 运行中直接复制 `app.db` 可能漏掉尚在 `app.db-wal` 中的最新写入；运行中请用 A，或同时复制 `-wal` 文件。

**恢复**

```bash
# 数据库文件
docker compose stop clash-sub
cp ~/backup.db data/app.db && rm -f data/app.db-wal data/app.db-shm
chown 65532:65532 data/app.db
docker compose start clash-sub

# JSON：后台“设置 → 导入备份”（会替换全部节点、订阅、模板、订阅源，单事务，失败不改动）
```

---

## 安全设计

| 要求 | 实现 |
|---|---|
| 仅本机监听 | 默认 `127.0.0.1:8080`；非回环地址启动时告警 |
| 密码存储 | argon2id（m=19 MiB, t=2, p=1，PHC 格式），常量时间比较；用户名错误时也执行一次哈希防时序探测 |
| 会话 | 服务端会话表，Cookie 只存随机 token，库中存 `HMAC-SHA256(SESSION_SECRET, token)`；`HttpOnly` + `Secure` + `SameSite=Lax`；7 天有效；改密码注销其他会话 |
| CSRF | SameSite=Lax + 所有非 GET 的 `/api` 请求必须带 `X-Requested-With: clash-sub` |
| 登录限速 | 每 IP 每分钟 5 次；连续失败 10 次锁定 15 分钟 |
| 订阅限速 | `/s/*` 每 IP 每分钟 60 次（含 404） |
| token | `crypto/rand` 32 字节 → 43 字符 base64url；内存索引（SHA-256）+ 常量时间比较 |
| 日志脱敏 | 只打印 token 前 6 位；不记录节点密码、管理员密码 |
| 客户端 IP | 只信任 `TRUSTED_PROXIES`（默认本机）发来的 `X-Real-IP` / 最右侧 `X-Forwarded-For` |
| SSRF | 仅 http/https、禁止 URL 内账号密码；**每次建立连接时**（DNS 解析后、包括重定向）检查目标 IP，拒绝回环/私网/链路本地/CGNAT/组播/文档保留等；不走环境代理；20 秒超时；5 MB 上限；最多 5 次重定向 |
| 响应头 | `X-Content-Type-Options`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、严格 CSP（`script-src 'self'`）、`X-Robots-Tag: noindex`、COOP/CORP、`robots.txt` 全站 Disallow |
| Host 头 | 从不使用 Host 构建链接，只用 `PUBLIC_BASE_URL` / 设置中的订阅域名 |
| SQL | 全部参数化；所有输入有长度与格式校验 |

---

## API

管理接口前缀 `/api/`（需登录，非 GET 需 `X-Requested-With: clash-sub`），统一 JSON，错误为 `{"error": "...", "code": "..."}`。订阅对象包含 `default_format`（`auto` | `clash` | `base64`，省略时为 `auto`）以及 `url`、`url_clash`（`url?target=clash`）、`url_base64`（`url?target=base64`）。

```
POST   /api/auth/login            {username, password}
POST   /api/auth/logout
POST   /api/auth/password         {old_password, new_password}
GET    /api/auth/me | /api/auth/session | /api/auth/meta

GET    /api/nodes                 ?q=&group=&enabled=     -> {items, tags}
GET    /api/nodes/types                                   -> [{type, schemes, base64, serverless}]
POST   /api/nodes                 {link} 或 {yaml} 或 {type, server, port, params, name, tags, enabled}
POST   /api/nodes/import          {text, tags?}           -> {ok:[], failed:[{line, code, reason, text}]}   text 可为链接 / base64 / YAML
GET    /api/nodes/:id/yaml                                -> {yaml}   单个节点的 Mihomo YAML
PATCH  /api/nodes/:id                                     可带 {yaml} 整体替换类型与全部字段
DELETE /api/nodes/:id
POST   /api/nodes/batch           {ids, action: enable|disable|delete}
POST   /api/nodes/reorder         {ids}
POST   /api/nodes/test            {ids}                   -> {results:[{id, ms, error}]}

GET    /api/subs                                          -> {items, base_url}
GET    /api/subs/:id
POST   /api/subs                  {name, default_format?: auto|clash|base64, template_id?, node_scope?, …}
PATCH  /api/subs/:id              任意字段，含 default_format（非法值 400 invalid_default_format）
DELETE /api/subs/:id
POST   /api/subs/:id/reset-token
GET    /api/subs/:id/preview      ?target=clash|base64

GET    /api/templates
GET    /api/templates/:id
POST   /api/templates
PATCH  /api/templates/:id
DELETE /api/templates/:id
POST   /api/templates/validate    {content}               -> {valid, issues:[{line, message, severity}]}
POST   /api/templates/preview     {sub_id, content, target}

GET    /api/sources
POST   /api/sources               {name, url, tags?}
PATCH  /api/sources/:id
DELETE /api/sources/:id
POST   /api/sources/:id/sync

GET    /api/stats
GET    /api/logs                  ?sub_id=&limit=
GET    /api/settings
PATCH  /api/settings
GET    /api/export
POST   /api/import

GET    /s/:token                  ?target=clash|base64 &flag=  (公开)
GET    /healthz                                         (公开)
```

---

## 目录结构

```
cmd/clash-sub/          程序入口（配置、信号、优雅退出、CLI 子命令）
internal/
  config/               环境变量
  model/                领域模型
  parser/               全部 24 种类型的分享链接解析与编码、Clash YAML 导入、校验、地区识别（含单元测试 / fuzz）
  generator/            Mihomo YAML / base64 生成、占位符、模板校验、内置模板（builtin/*.yaml，编译进二进制）；testdata/all-types.yaml 为全类型样例
  service/              业务逻辑：去重、缓存与失效、订阅渲染、远程同步、认证、备份
  store/                SQLite 访问与迁移
  security/             argon2id、token、限速、客户端 IP、SSRF 安全抓取
  handler/              HTTP 路由、中间件、静态资源（含集成测试与基准）
web/                    Vue 3 前端（src/），构建产物 dist/ 通过 embed 打包
  src/i18n/zh-CN.js     全部界面文案
  src/assets/fonts/     本地字体（Inter、JetBrains Mono，OFL 许可）
third_party/yaml.v3/    打了 2 个小补丁的 yaml.v3（见 PATCHED.md）
deploy/                 systemd 单元与环境文件示例
scripts/smoke.sh        端到端冒烟测试；scripts/bench/ HTTP 压测工具
Dockerfile, docker-compose.yml, Caddyfile, .env.example, Makefile
```

---

## 开发与测试

```bash
make web            # 构建前端（npm ci && vite build）
make build          # 构建当前平台静态二进制 bin/clash-sub
make build-all      # linux/amd64 + linux/arm64
make test           # go vet + go test
make lint           # golangci-lint
make bench          # 生成器与 /s/ 基准
MIHOMO_BIN=/path/mihomo make mihomo-test   # 用真实 mihomo -t 校验每个内置模板 × 全协议节点
PASS=你的密码 scripts/smoke.sh               # 对运行中的实例做端到端冒烟
go run ./scripts/bench -url http://127.0.0.1:8080/s/<token> -n 3000 -c 8
```

前端开发：`cd web && npm run dev`（代理 `/api`、`/s/` 到 8080）。

### 验收结果（本仓库在 linux/arm64、2 vCPU 上实测）

| 项 | 结果 |
|---|---|
| `go test ./...`（含 `-race`） | 通过；parser / generator / handler / security / store 均有测试，每个新解析器都有畸形输入用例（含行号断言），fuzz（新增全部链接种子）与 40 万次随机变异压测无 panic、解析成功的链接都能重新编码 |
| `go vet` / `golangci-lint` v2.15（standard + gosec、errorlint、revive、bodyclose…） | 0 issues |
| `mihomo -t`（Mihomo v1.19.33，官方 release） | 3 个内置模板 × 63 个节点（**全部 24 种类型**：旧 6 种的各种传输 + 16 条新链接 + `testdata/all-types.yaml` 中每种类型的 YAML，含 AmneziaWG、WireGuard peers、mieru port-range、ss shadow-tls、snell shadow-tls、smux 等），以及零节点与过期配置，共 7 份配置全部通过；线上 `/s/` 实际输出（42 个节点、24 种类型）也通过 |
| `/s/<token>` 500 节点（YAML 约 160 KB），真实 HTTP | 命中缓存：P50 1.1 ms / **P95 5.0 ms**（并发 8）；每次都未命中缓存：P50 13.8 ms / **P95 15.4 ms** |
| 内存 RSS | 空闲约 22 MB；500 节点压测（缓存不断失效 + 8 并发）峰值 **约 53 MB** |
| 无头浏览器 | 7 个页面 + 3 个弹窗 × 浅/深色 × 320/375/768/1024/1440/1920/3840px：无横向溢出、0 控制台错误、axe WCAG 2 A/AA 0 违规（1.0.0）；1.1.0 复测节点页与编辑弹窗（表单 / YAML 页签，5 种类型）× 浅/深色 × 320/375/768/1440/1920px：无横向溢出、0 控制台错误；1.2.0 复测订阅页、新建/编辑弹窗、分享弹窗（两种链接）、预览（两种格式）× 浅/深色 × 320/375/1440px：无横向溢出、0 控制台错误/警告、axe WCAG 2 A/AA 0 违规 |

---

## 未说明事项的决定

需求文档要求“遇到未说明的地方选择最简单、最安全的方案，并列出决定”：

**数据与存储**
1. 在规定的 6 张表之外增加：`sessions`（服务端会话）、`sources`（远程订阅源）、`pull_stats`（按小时的拉取计数，使“近 24 小时拉取”不受日志保留条数影响，保留 8 天）、`schema_migrations`（迁移版本）。`nodes` 增加 `source_id`，`subs` 增加 `scope_tags_json`（按分组选择时的分组列表）与 `default_format`（1.2.0，`auto`/`clash`/`base64`，带 CHECK 约束）。
2. `nodes.name` 建唯一索引；重名时追加“ 2”“ 3”… 名称最长 128 字符。
3. `params_json` 直接存 Mihomo 的代理字段（除 name/type/server/port），生成时结构化拷贝，不做二次映射。
4. `raw` 保存导入时的原始链接；在后台修改服务器/端口/参数后，`raw` 会按新字段重新生成。base64 输出始终由结构化字段编码（保证编辑立即生效）。
5. SQLite：WAL、`synchronous=NORMAL`、`busy_timeout=5000`、`temp_store=MEMORY`（兼容只读根文件系统）、最多 4 个连接；数据库文件权限 0600。数据库版本高于程序时拒绝启动。
6. 时间以 UTC Unix 秒存储，界面按浏览器本地时区显示。

**订阅生成**
7. 输出格式优先级：`?target=` > `?flag=` > 订阅默认格式（非 `auto` 时）> User-Agent；`?target=` 非法时先于 token 校验返回 400（与 1.1.0 相同）；无法识别的 UA 默认 Mihomo YAML；非法 `target` 返回 400；sing-box 返回 501（`Generator` 接口已预留）。
8. 过期订阅返回 200 的最小配置：无节点、一个“⚠️ 订阅已过期”分组（DIRECT）+ `MATCH` 规则，并在 `Subscription-Userinfo` 中带 `expire`；base64 格式过期时返回空内容。禁用与不存在一律 404。
9. `Subscription-Userinfo` 仅在设置了流量上限/已用或到期时间时返回；`upload` 恒为 0。`Profile-Update-Interval` 默认 24，可在设置中改（1–168）。base64 输出的文件扩展名为 `.txt`、类型为 `text/plain`。
10. 占位符只在 `proxy-groups[].proxies` 中作为完整列表项生效；`REGION` 支持逗号/竖线分隔多个代码，匹配“节点标签”或“名称中的内置地区关键词”；导入时自动根据名称打地区标签。展开后为空的分组删除（并移除引用），被规则引用的空分组回退为 DIRECT。
11. 模板中的 `proxies` 被订阅节点整体替换（校验时给出警告）；生成的 `proxies` 插入在 `proxy-groups` 之前。节点名与分组名/内置策略（DIRECT 等）冲突时，输出中给节点名追加“ ·”。
12. 缓存：按（订阅, 格式）缓存最终输出；任何写操作（节点、订阅、模板、设置、导入、同步）递增全局版本号并清空缓存；并发未命中合并为一次渲染（singleflight）；到期判断每次请求实时进行。
13. 内置 3 个模板首次启动写入且只读（需“复制”后修改），保证默认模板始终可用；被订阅使用的模板不能删除（409）。内置模板的分流规则使用 MetaCubeX meta-rules-dat 的 `mrs` 规则集（由客户端经 jsDelivr 下载，与管理后台“不用 CDN”的要求无关）。
14. 访问日志异步批量写入（不阻塞请求），每 200 条或每 10 分钟裁剪到保留条数（默认 1000）。

**安全**
15. 首次启动若 `ADMIN_PASS` 为空、等于 `change-me` 或少于 8 位，拒绝启动；之后修改密码在后台进行，`-reset-admin` 用于找回。
16. 会话 7 天固定有效期；改密码注销其他所有会话；登出删除会话。未设置 `SESSION_SECRET` 时随机生成并存入数据库（会告警）。
17. 登录限速：每 IP 每分钟 5 次（成功与失败都计数）；连续失败 10 次锁定 15 分钟，15 分钟内无新失败则计数清零；限速状态在内存中，重启后清空。订阅接口每 IP 每分钟 60 次固定窗口。
18. CSRF 头固定为 `X-Requested-With: clash-sub`。Cookie `Secure` 属性：`COOKIE_SECURE=auto` 时在 HTTPS（经可信反代的 `X-Forwarded-Proto`）或订阅域名为 https 时开启。
19. 可信反代默认只有本机，可用 `TRUSTED_PROXIES` 扩展；优先 `X-Real-IP`，其次从右往左第一个不可信的 `X-Forwarded-For`。
20. CSP 需要 `style-src 'unsafe-inline'`（CodeMirror 与 Vue 的动态样式）；脚本严格 `'self'`，主题初始化脚本为独立文件以避免内联脚本。
21. 远程订阅：同步时 UA 为 `clash.meta (clash-sub)`；不使用 `HTTP(S)_PROXY` 环境代理（否则无法校验真实目标地址）；同步间隔为全局设置（默认 360 分钟，0 关闭），每个订阅源可单独启停并附加标签；删除订阅源会删除其节点。
22. 节点延迟测试（1.3.0 起）在服务器上用 Mihomo v1.19.33 的 `adapter.ParseProxy` 建立出站，调用 `URLTest` 经节点对 `LATENCY_TEST_URL` 发 HEAD 请求计时，与 Mihomo 客户端 `url-test` 一致，包含协议握手与认证，UDP/QUIC 协议也能测；每次测试临时建立、测完关闭，并发 32；结果：毫秒 / `timeout` / `failed`（附原因）/ `invalid`（Mihomo 拒绝该配置，附原因）/ `na`（没有固定服务器的组网类、WireGuard peers、mieru port-range）。测的是**服务器**到节点、再到测试 URL 的延迟，不是客户端设备。
23. 输入上限：节点总数 10000、导入文本 2 MB、模板 256 KB、节点参数 64 KB（1.1.0 起，因 OpenVPN 节点内嵌证书；单节点 YAML 同为 64 KB）、单条分享链接 16 KB（tt:// 可内嵌证书链）、标签每个 ≤32 字符且最多 16 个、JSON 备份 64 MB。
24. JSON 备份包含订阅 token，不含管理员凭据、会话密钥和访问日志；导入为整体替换（单事务，先校验后写入，同时清空访问日志）。另提供 `-backup` 命令做 SQLite 在线快照（文件权限 0600）。
25. 订阅域名：后台设置优先，留空则用 `PUBLIC_BASE_URL`；都没有时界面提示，不生成链接。

**前端与其他**
26. 前端用 JavaScript（非 TypeScript），i18n 为轻量的 `t()` 函数 + 集中字典；图标 lucide（打包进产物）；二维码 `qrcode` 库；节点参数编辑使用 JSON（CodeMirror JSON 模式），模板使用 YAML；模板校验以服务端为准（防抖 500 ms），预览可使用未保存内容（额外接口 `POST /api/templates/preview`）。
27. 字体只打包 Latin 子集（Inter / JetBrains Mono，woff2，约 170 KB）；中文与 emoji 使用系统字体。
28. 排序使用上移/下移按钮与“排序值”字段（无拖拽，保证键盘可用）；节点列表先渲染 200 条，按需“加载更多”。
29. 主题在“跟随系统 → 浅色 → 深色”间循环，存于 `localStorage.theme`；工具提示由统一组件定位并限制在视口内。
30. 日志使用 Go `log/slog`，默认 JSON；访问路径中的 token 自动脱敏。设置了默认 Go 软内存上限 64 MiB。
31. `gopkg.in/yaml.v3` 以 `replace` 引入本地补丁版：① emoji 等 4 字节字符不再被转义成 `\UXXXXXXXX`（旗帜 emoji 节点名可读）；② 修复编码器事件队列不回收导致的内存膨胀（500 节点单次渲染分配从 21 MB 降到 3.4 MB）。
32. Docker：distroless `static-debian12:nonroot`（uid 65532），只读根文件系统、去掉全部 capability；compose 中应用和 Caddy 均用 host 网络，使应用仍只监听 127.0.0.1。

---

## 已知限制

- sing-box 输出仅为预留接口（返回 501）。
- 流量为手动填写的展示字段，不做真实统计（按需求）。
- 分享链接层面：`ss` 链接插件仅支持 obfs 与 v2ray-plugin（YAML 无此限制）；vless 链接仅 `encryption=none`；kcp/quic 传输不支持；`mieru://`（protobuf）、`vpn://`（AmneziaVPN）、`socks4://` 不支持；mierus 多端口只取第一组；snell / ssh 链接为本项目约定格式，不进入 base64 订阅。
- shadowquic、masque、gost-relay、openvpn、tailscale、zerotier、easytier 没有通用分享链接，只能通过 YAML 导入 / 编辑，也不会出现在 base64 输出中。
- `mihomo -t` 只做配置解析期校验：部分协议（如 WireGuard 密钥）在首次连接时才校验，因此 `-t` 通过不代表密钥一定有效。
- 节点的 `dialer-proxy` 原样透传；若引用的代理/分组不在该订阅中（或因重名被追加了序号），需自行调整。
- 组网类节点（tailscale / zerotier / easytier）的 `state-dir` 等路径在客户端设备上解析，请按客户端环境填写。
- 限速与登录锁定状态保存在内存中，进程重启后清零；锁定按 IP 计算。
- 远程订阅源若位于代理之后无法访问（为保证 SSRF 校验不使用环境代理）。
- 英文界面尚未提供（文案已集中，新增 `en-US.js` 即可）。

---

## 更新记录

**1.12.0**
- 新增潮汐（Tidal）节点类型：导入 `tidal://密码@host:port?sni=&pin=#名称` 分享链接（IPv4 / IPv6 / 域名），密码 URL 解码保存，全部查询参数原样保留，再编码时无损写回。
- 潮汐只输出到普通订阅（base64，给 dae 的 tidal 分支使用）；Clash / Mihomo YAML 与 Stash YAML 中自动略过；延迟测试显示“—”。
- 节点表单 / YAML 编辑支持潮汐；地区标签照常按名称识别。

**1.11.0**
- 新增 tsubasa 节点类型（显示名 tsubasa）：导入 `tsubasa://密码@host:port[,host2:port2]?…#名称` 分享链接（IPv4 / IPv6 / 域名），密码 URL 解码保存，全部查询参数（含 `ipv6=1` 等未知参数）与多服务器原样保留，再编码时无损写回。
- tsubasa 只输出到普通订阅（base64，给 dae 使用）；Clash / Mihomo YAML 与 Stash YAML 中自动略过（两者都不支持该协议）；延迟测试显示“—”（Mihomo 内核不支持）。
- 节点表单 / YAML 编辑支持 tsubasa；地区标签照常按名称识别。

**1.3.0**
- 延迟测试由 TCP 握手改为 Mihomo 真实延迟（`url-test` 同款，引入 `github.com/metacubex/mihomo` v1.19.33 作为库）；UDP/QUIC 协议不再跳过；新增 `LATENCY_TEST_URL`、`LATENCY_TIMEOUT_MS`、`LATENCY_UNIFIED_DELAY`；API 结果新增 `detail` 字段与 `failed`/`invalid` 错误码（不再返回 `udp`/`unreachable`）；前端每批 32 个节点，悬停显示失败原因。
- 代价：二进制约 13 MB → 约 45 MB，空闲内存约 22 MB → 约 90 MB。

**1.2.0**
- 订阅新增“默认格式”（`default_format`：`auto` 自动识别 / `clash` / `base64`），新建/编辑弹窗可选；数据库迁移 2，已有订阅为 `auto`。
- `/s/<token>` 格式优先级：`?target=` > `?flag=` > 默认格式（非 auto）> User-Agent > Mihomo YAML；过期 / 禁用处理不变；缓存按最终格式区分。
- 订阅卡片显示“Clash 订阅”（`?target=clash`）与“普通订阅”（`?target=base64`）两条链接，各自复制 + 二维码；`clash://install-config` 一键导入只用于 Clash 链接（导入的链接现在带 `?target=clash`）；提示普通订阅会跳过仅支持 YAML 的类型。
- 预览弹窗默认打开订阅的默认格式，可切换两种格式。
- API：订阅对象新增 `default_format`、`url_clash`、`url_base64`；新增 `GET /api/subs/:id`；非法 `default_format` 返回 400。JSON 备份包含 `default_format`，旧备份导入时视为 `auto`。

**1.1.0**
- 节点类型从 6 种扩展到 Mihomo v1.19.x 的全部 24 种出站代理：新增 anytls、ssr、hysteria (v1)、socks5、http(s)、snell、wireguard（含 AmneziaWG）、mieru、ssh、sudoku、trusttunnel、shadowquic、masque、gost-relay、openvpn、tailscale、zerotier、easytier。
- 新增分享链接：`anytls://`、`ssr://`、`hysteria://`、`wireguard://` / `wg://`、`socks5://` / `socks://` / `socks5h://`、`http(s)://`、`snell://`、`mierus://`、`ssh://`、`sudoku://`、`tt://`（见“支持的节点类型”）。
- 手动导入可直接粘贴 Clash/Mihomo YAML 或 base64 订阅；YAML 全字段透传；伪类型 direct/dns/reject/rematch 给出明确提示。
- 节点编辑弹窗新增 YAML 页签（完整 Mihomo 节点配置，带行号错误）；新增 `GET /api/nodes/types`、`GET /api/nodes/:id/yaml`，`POST/PATCH /api/nodes` 支持 `yaml` 字段。
- Shadowsocks 加密方式与 sing-shadowsocks2 对齐（新增 aegis、ccm、gcm-siv、lea、ascon 等及 2022-blake3 的 ccm/chacha8）。
- 地区识别新增 19 个地区（VN/TH/MY/PH/ID/IT/ES/CH/SE/BR/AR/AE/IL/ZA/MX/NZ/IE/PL/UA），两字母代码区分大小写，避免误判。
- 节点参数上限 16 KB → 64 KB，单条链接上限 8 KB → 16 KB；延迟测试识别更多 UDP 协议与无服务器节点。
- 数据库结构无变化，可直接从 1.0.0 升级。

