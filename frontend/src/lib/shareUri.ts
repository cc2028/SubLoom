import type { ProxyNode } from '@/types'

function formatHost(server: string): string {
  const s = server.trim()
  if (s.includes(':') && !s.startsWith('[')) {
    return `[${s}]`
  }
  return s
}

function toBase64Utf8(input: string): string {
  const bytes = new TextEncoder().encode(input)
  let bin = ''
  for (let i = 0; i < bytes.length; i++) {
    bin += String.fromCharCode(bytes[i])
  }
  return btoa(bin)
}

function buildQuery(entries: Array<[string, string | number | boolean | undefined | null]>): string {
  const params = new URLSearchParams()
  for (const [k, v] of entries) {
    if (v === undefined || v === null || v === '') continue
    params.set(k, String(v))
  }
  const s = params.toString()
  return s ? `?${s}` : ''
}

export function buildNodeShareUri(node: ProxyNode): string {
  const cfg = node.config || {}
  const host = formatHost(node.server)
  const port = node.port
  const hash = node.name ? `#${encodeURIComponent(node.name)}` : ''
  const proto = node.protocol.toLowerCase()

  switch (proto) {
    case 'vless': {
      const security = cfg.reality_public_key ? 'reality' : cfg.tls ? 'tls' : 'none'
      const q = buildQuery([
        ['encryption', cfg.encryption || 'none'],
        ['security', security],
        ['type', cfg.network || 'tcp'],
        ['flow', cfg.flow],
        ['sni', cfg.sni],
        ['fp', cfg.fingerprint],
        ['pbk', cfg.reality_public_key],
        ['sid', cfg.reality_short_id],
        ['alpn', cfg.alpn?.join(',')],
        ['host', cfg.host],
        ['path', cfg.path],
        ['serviceName', cfg.service_name],
        ['allowInsecure', cfg.skip_cert_verify ? 1 : undefined],
      ])
      return `vless://${encodeURIComponent(cfg.uuid || '')}@${host}:${port}${q}${hash}`
    }

    case 'vmess': {
      const payload: Record<string, string> = {
        v: '2',
        ps: node.name || `${node.server}:${port}`,
        add: node.server,
        port: String(port),
        id: cfg.uuid || '',
        aid: String(cfg.alter_id ?? 0),
        net: cfg.network || 'tcp',
        type: 'none',
        host: cfg.host || '',
        path: cfg.path || '',
        tls: cfg.tls ? 'tls' : '',
        sni: cfg.sni || '',
        fp: cfg.fingerprint || '',
      }
      if (cfg.alpn?.length) {
        payload.alpn = cfg.alpn.join(',')
      }
      if (cfg.skip_cert_verify) {
        payload.skip_cert_verify = 'true'
      }
      return `vmess://${toBase64Utf8(JSON.stringify(payload))}`
    }

    case 'trojan': {
      const q = buildQuery([
        ['security', cfg.tls === false ? 'none' : 'tls'],
        ['type', cfg.network || 'tcp'],
        ['sni', cfg.sni],
        ['fp', cfg.fingerprint],
        ['alpn', cfg.alpn?.join(',')],
        ['host', cfg.host],
        ['path', cfg.path],
        ['serviceName', cfg.service_name],
        ['allowInsecure', cfg.skip_cert_verify ? 1 : undefined],
      ])
      return `trojan://${encodeURIComponent(cfg.password || '')}@${host}:${port}${q}${hash}`
    }

    case 'ss': {
      const userInfo = toBase64Utf8(`${cfg.method || 'aes-256-gcm'}:${cfg.password || ''}`)
      const q = buildQuery([['plugin', cfg.plugin]])
      return `ss://${userInfo}@${host}:${port}${q}${hash}`
    }

    case 'hysteria2':
    case 'hy2': {
      const q = buildQuery([
        ['sni', cfg.sni],
        ['insecure', cfg.skip_cert_verify ? 1 : undefined],
        ['obfs', cfg.obfs],
        ['obfs-password', cfg.obfs_password],
        ['mport', cfg.ports],
        ['alpn', cfg.alpn?.join(',')],
      ])
      return `hysteria2://${encodeURIComponent(cfg.password || '')}@${host}:${port}${q}${hash}`
    }

    case 'tuic': {
      const q = buildQuery([
        ['sni', cfg.sni],
        ['congestion_control', cfg.congestion_control],
        ['udp_relay_mode', cfg.udp_relay_mode],
        ['alpn', cfg.alpn?.join(',')],
        ['allow_insecure', cfg.skip_cert_verify ? 1 : undefined],
      ])
      return `tuic://${encodeURIComponent(cfg.uuid || '')}:${encodeURIComponent(cfg.password || '')}@${host}:${port}${q}${hash}`
    }

    case 'socks5':
    case 'socks': {
      const auth =
        cfg.username || cfg.password
          ? `${toBase64Utf8(`${cfg.username || ''}:${cfg.password || ''}`)}@`
          : ''
      return `socks://${auth}${host}:${port}${hash}`
    }

    case 'http': {
      const scheme = cfg.tls ? 'https' : 'http'
      const auth =
        cfg.username || cfg.password
          ? `${encodeURIComponent(cfg.username || '')}:${encodeURIComponent(cfg.password || '')}@`
          : ''
      return `${scheme}://${auth}${host}:${port}${hash}`
    }

    default:
      return `${proto}://${host}:${port}${hash}`
  }
}
