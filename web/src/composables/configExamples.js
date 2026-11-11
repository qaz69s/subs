// Snippets for the config editor's "插入示例" menu, grouped by format.

const minimal = `# 最简可用：全部走代理
# 节点通过 proxy-providers 拉取：用「插入订阅链接」替换 url
mixed-port: 7890
mode: rule
log-level: info
proxy-providers:
  nodes:
    type: http
    url: "https://把这里换成订阅链接"
    interval: 3600
    health-check:
      enable: true
      url: https://www.gstatic.com/generate_204
      interval: 300
proxy-groups:
  - name: 节点选择
    type: select
    proxies: [自动选择, DIRECT]
    use: [nodes]
  - name: 自动选择
    type: url-test
    url: https://www.gstatic.com/generate_204
    interval: 300
    use: [nodes]
rules:
  - MATCH,节点选择
`

const lite = `# 精简分流：国内直连、国外代理、按地区自动测速
# 节点通过 proxy-providers 拉取：用「插入订阅链接」替换 url，地区分组用 filter 按名称筛选
mixed-port: 7890
mode: rule
log-level: info
ipv6: false
dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  nameserver:
    - https://doh.pub/dns-query
    - https://dns.alidns.com/dns-query
proxy-providers:
  nodes:
    type: http
    url: "https://把这里换成订阅链接"
    interval: 3600
    health-check:
      enable: true
      url: https://www.gstatic.com/generate_204
      interval: 300
proxy-groups:
  - name: 节点选择
    type: select
    proxies: [自动选择, 香港, 日本, 新加坡, 美国, DIRECT]
    use: [nodes]
  - name: 自动选择
    type: url-test
    url: https://www.gstatic.com/generate_204
    interval: 300
    use: [nodes]
  - name: 香港
    type: url-test
    use: [nodes]
    filter: "(?i)港|hk|hong ?kong"
  - name: 日本
    type: url-test
    use: [nodes]
    filter: "(?i)日本|jp|japan"
  - name: 新加坡
    type: url-test
    use: [nodes]
    filter: "(?i)新加坡|狮城|sg|singapore"
  - name: 美国
    type: url-test
    use: [nodes]
    filter: "(?i)美国|us|united ?states"
rules:
  - GEOSITE,private,DIRECT
  - GEOIP,private,DIRECT,no-resolve
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
`

const dae = `# dae 配置：节点通过 subscription 拉取，dae 要用 base64 链接
# 用「插入订阅链接」替换下面的链接
# 下载到 /etc/dae/config.dae 后，权限需为 600
global {
  tproxy_port: 12345
  log_level: info
  wan_interface: auto
  # 软路由给局域网代理时填 LAN 网卡，如 lan_interface: br-lan
  auto_config_kernel_parameter: true
  tcp_check_url: 'http://cp.cloudflare.com,1.1.1.1,2606:4700:4700::1111'
  udp_check_dns: 'dns.google:53,8.8.8.8,2001:4860:4860::8888'
  dial_mode: domain
}

subscription {
  mysub: 'https://把这里换成订阅链接?target=base64'
}

dns {
  upstream {
    alidns: 'udp://223.5.5.5:53'
    googledns: 'tcp+udp://8.8.8.8:53'
  }
  routing {
    request {
      qname(geosite:cn) -> alidns
      fallback: googledns
    }
  }
}

group {
  proxy {
    policy: min_moving_avg
  }
}

routing {
  pname(NetworkManager, systemd-resolved, dnsmasq) -> must_direct
  dip(224.0.0.0/3, 'ff00::/8') -> direct
  dip(geoip:private) -> direct
  dip(geoip:cn) -> direct
  domain(geosite:cn) -> direct
  fallback: proxy
}
`

const text = `# 通用文本：内容原样下发，不做任何替换
`

export const examples = {
  mihomo: [
        { key: 'minimal', label: '最简可用', content: minimal },
    { key: 'lite', label: '精简分流', content: lite },
  ],
  dae: [{ key: 'dae', label: 'dae 基础配置', content: dae }],
  text: [{ key: 'text', label: '空白文本', content: text }],
}

export const starters = { mihomo: minimal, dae, text }

export const formatLabels = { mihomo: 'Mihomo', dae: 'dae', text: '通用文本' }
