// One subscription link for every client: the server picks Mihomo YAML or
// a base64 link list from the client's User-Agent.
export function subLinks(sub) {
  const url = sub?.url || ''
  if (!url) return { url: '', clashDeep: '' }
  const name = encodeURIComponent(sub.name || '')
  return {
    url,
    clashDeep: `clash://install-config?url=${encodeURIComponent(url)}&name=${name}`,
  }
}
