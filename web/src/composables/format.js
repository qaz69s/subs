import { t } from '../i18n'
import { toast } from './toast'

export function fmtBytes(n) {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(v >= 10 ? 1 : 2)} ${u[i]}`
}

const pad = (n) => String(n).padStart(2, '0')

export function fmtDate(s, withTime = true) {
  if (!s) return ''
  const d = new Date(s)
  const date = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  return withTime ? `${date} ${pad(d.getHours())}:${pad(d.getMinutes())}` : date
}

export function fmtRelative(s) {
  if (!s) return ''
  const diff = (Date.now() - new Date(s).getTime()) / 1000
  if (diff < 0) {
    const days = Math.ceil(-diff / 86400)
    return t('common.inDays', { n: days })
  }
  if (diff < 60) return t('common.justNow')
  if (diff < 3600) return t('common.minutesAgo', { n: Math.floor(diff / 60) })
  if (diff < 86400) return t('common.hoursAgo', { n: Math.floor(diff / 3600) })
  if (diff < 86400 * 30) return t('common.daysAgo', { n: Math.floor(diff / 86400) })
  return fmtDate(s, false)
}

// datetime-local <-> ISO
export function toLocalInput(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
export function fromLocalInput(v) {
  if (!v) return null
  return new Date(v).toISOString()
}

export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(ta)
      if (!ok) throw new Error('copy failed')
    }
    toast.success(t('common.copied'))
    return true
  } catch {
    toast.error(t('common.copyFailed'))
    return false
  }
}

// Every Mihomo outbound proxy type (v1.19.x). Order = order in the type picker.
// schemes: share-link prefixes accepted on import ([] = YAML only).
// serverless: no server/port of its own. portOptional: may use another field.
// params: the starting "advanced params" for a new node in the form editor.
export const nodeTypes = [
  { type: 'vmess', label: 'VMess', schemes: ['vmess'], params: { uuid: '', alterId: 0, cipher: 'auto', udp: true } },
  { type: 'vless', label: 'VLESS', schemes: ['vless'], params: { uuid: '', udp: true, tls: true, servername: '' } },
  { type: 'trojan', label: 'Trojan', schemes: ['trojan'], params: { password: '', udp: true, sni: '' } },
  { type: 'ss', label: 'Shadowsocks', schemes: ['ss'], params: { cipher: 'aes-256-gcm', password: '', udp: true } },
  { type: 'ssr', label: 'ShadowsocksR', schemes: ['ssr'], params: { cipher: 'chacha20-ietf', password: '', obfs: 'plain', protocol: 'origin', udp: true } },
  { type: 'hysteria', label: 'Hysteria', schemes: ['hysteria'], params: { 'auth-str': '', up: '30 Mbps', down: '200 Mbps', sni: '' } },
  { type: 'hysteria2', label: 'Hysteria2', schemes: ['hysteria2', 'hy2'], params: { password: '', sni: '' } },
  { type: 'tuic', label: 'TUIC', schemes: ['tuic'], params: { uuid: '', password: '', alpn: ['h3'], 'congestion-controller': 'bbr' } },
  { type: 'juicity', label: 'Juicity', schemes: ['juicity'], params: { uuid: '', password: '', sni: '', 'congestion-controller': 'bbr', udp: true } },
  { type: 'tsubasa', label: 'tsubasa', schemes: ['tsubasa'], params: { password: '', obfs: 'tls' } },
  { type: 'tidal', label: '潮汐 Tidal', schemes: ['tidal'], params: { password: '', sni: '', pin: '' } },
  { type: 'anytls', label: 'AnyTLS', schemes: ['anytls'], params: { password: '', sni: '', 'client-fingerprint': 'chrome', udp: true } },
  { type: 'socks5', label: 'SOCKS5', schemes: ['socks5', 'socks'], params: { username: '', password: '', udp: true } },
  { type: 'http', label: 'HTTP(S)', schemes: ['http', 'https'], params: { username: '', password: '', tls: false } },
  { type: 'snell', label: 'Snell', schemes: ['snell'], params: { psk: '', version: 4, udp: true } },
  { type: 'wireguard', label: 'WireGuard', schemes: ['wireguard', 'wg'], portOptional: true, params: { 'private-key': '', 'public-key': '', ip: '172.16.0.2', 'allowed-ips': ['0.0.0.0/0'], udp: true } },
  { type: 'mieru', label: 'Mieru', schemes: ['mierus'], portOptional: true, params: { transport: 'TCP', username: '', password: '', multiplexing: 'MULTIPLEXING_LOW' } },
  { type: 'ssh', label: 'SSH', schemes: ['ssh'], params: { username: 'root', password: '' } },
  { type: 'sudoku', label: 'Sudoku', schemes: ['sudoku'], params: { key: '', 'aead-method': 'chacha20-poly1305', 'table-type': 'prefer_ascii' } },
  { type: 'trusttunnel', label: 'TrustTunnel', schemes: ['tt'], params: { username: '', password: '', sni: '', udp: true } },
  { type: 'shadowquic', label: 'ShadowQUIC', schemes: [], params: { username: '', password: '', sni: '' } },
  { type: 'masque', label: 'MASQUE', schemes: [], params: { 'private-key': '', 'public-key': '', ip: '172.16.0.2/32', mtu: 1280, udp: true } },
  { type: 'gost-relay', label: 'GOST Relay', schemes: [], params: { username: '', password: '', tls: true } },
  { type: 'openvpn', label: 'OpenVPN', schemes: [], params: { proto: 'udp', username: '', password: '', ca: '', udp: true } },
  { type: 'tailscale', label: 'Tailscale', schemes: [], serverless: true, params: { 'auth-key': '', hostname: 'mihomo', udp: true } },
  { type: 'zerotier', label: 'ZeroTier', schemes: [], serverless: true, params: { network: '', udp: true } },
  { type: 'easytier', label: 'EasyTier', schemes: [], serverless: true, params: { 'network-name': '', 'network-secret': '', peers: [], udp: true } },
]
export const typeInfo = Object.fromEntries(nodeTypes.map((x) => [x.type, x]))
export const typeLabels = Object.fromEntries(nodeTypes.map((x) => [x.type, x.label]))

// Hide a server for display, leaving only enough to tell its kind: IPv4 keeps
// its first octet (160.*.*.*), IPv6 its first group (2001:****), a domain its
// first character and TLD (v***.xyz). Nothing narrower than a /8 is shown.
export function maskServer(s) {
  if (!s) return s
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return `${s.split('.')[0]}.*.*.*`
  if (s.includes(':')) return `${s.split(':')[0] || ''}:****`
  const labels = s.split('.')
  if (labels.length < 2) return s.slice(0, 1) + '***'
  return `${labels[0].slice(0, 1)}***.${labels[labels.length - 1]}`
}

// Replace every occurrence of the node's server in a text (e.g. an error detail).
export function maskIn(text, server) {
  if (!text || !server) return text
  return text.split(server).join(maskServer(server))
}

// "server:port" for display; overlay types have none, mieru may use a range.
export function nodeAddress(n, masked = false) {
  if (!n.server) return '—'
  const s = masked ? maskServer(n.server) : n.server
  if (n.port) return `${n.server.includes(':') ? `[${s}]` : s}:${n.port}`
  const range = n.params && n.params['port-range']
  return range ? `${s}:${range}` : s
}

// Minimal YAML scalar quoting for the skeleton of a brand-new node.
function yq(v) {
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  return JSON.stringify(String(v))
}

// YAML skeleton of a new node of a type (the YAML editor's starting point).
export function yamlSkeleton(type, name = '', server = '', port = 443) {
  const info = typeInfo[type] || typeInfo.trojan
  const lines = [`name: ${yq(name || `${info.label} 节点`)}`, `type: ${info.type}`]
  if (!info.serverless) lines.push(`server: ${yq(server || 'example.com')}`, `port: ${Number(port) || 443}`)
  for (const [k, v] of Object.entries(info.params)) {
    lines.push(Array.isArray(v) ? `${k}: [${v.map(yq).join(', ')}]` : `${k}: ${yq(v)}`)
  }
  return lines.join('\n') + '\n'
}
