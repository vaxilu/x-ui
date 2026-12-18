import type { InboundInput, InboundSettings, RealitySettings, Security, TlsSettings, Transport } from '@/api/inbound'
import type { Core, Protocol, ProxyMatrix, SecurityType } from '@/api/proxy'
import { CertDomains } from '@/api/certificate'

const VISION_FLOW = 'xtls-rprx-vision'

// shadowsocks 2022 加密方式要求的密钥字节数；其他加密方式不带密钥
const SS2022_KEY_BYTES: Record<string, number> = {
  '2022-blake3-aes-128-gcm': 16,
  '2022-blake3-aes-256-gcm': 32,
}

const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/
const SHORT_ID = /^([0-9a-f]{2}){0,8}$/i
// Go 的 base64.StdEncoding：必须带填充
const STD_BASE64 = /^([A-Za-z0-9+/]{4})*([A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/

// 未选证书时 certificate_id 为 null，提交为 0
type TlsDraft = Omit<TlsSettings, 'certificate_id'> & { certificate_id: number | null }

// 入站表单的编辑状态：所有类型的字段都保留，切换类型时不丢已填的值，提交时只取当前类型用到的字段
export class InboundDraft {
  port: number | null = InboundDraft.randomPort()
  listen = ''
  remark = ''
  enabled = true
  protocol: Protocol = 'vless'
  core: Core = 'xray'
  transport: Required<Transport> = { type: 'tcp', path: '', host: '', service_name: '', mode: 'auto' }
  security: { type: SecurityType; tls: TlsDraft; reality: RealitySettings } = {
    type: 'none',
    tls: { certificate_id: null, server_name: '', alpn: [] },
    reality: { target: '', server_names: [], private_key: '', short_ids: [InboundDraft.randomShortId()] },
  }
  settings: Required<InboundSettings> = {
    flow: '',
    method: '',
    password: '',
  }

  static create(matrix: ProxyMatrix): InboundDraft {
    const draft = new InboundDraft()
    draft.normalize(matrix)
    return draft
  }

  static from(inbound: InboundInput): InboundDraft {
    const draft = new InboundDraft()
    draft.port = inbound.port
    draft.listen = inbound.listen
    draft.remark = inbound.remark
    draft.enabled = inbound.enabled
    draft.protocol = inbound.protocol
    draft.core = inbound.core
    Object.assign(draft.transport, inbound.transport)
    const { tls, reality } = inbound.security
    draft.security.type = inbound.security.type
    if (tls) {
      draft.security.tls = { certificate_id: tls.certificate_id || null, server_name: tls.server_name, alpn: [...(tls.alpn ?? [])] }
    }
    if (reality) {
      const { target, server_names, private_key, short_ids } = reality
      draft.security.reality = { target, server_names: [...(server_names ?? [])], private_key, short_ids: [...(short_ids ?? [])] }
    }
    Object.assign(draft.settings, inbound.settings)
    return draft
  }

  // 深拷贝，React 状态按不可变方式更新
  clone(): InboundDraft {
    return Object.assign(new InboundDraft(), structuredClone({ ...this }))
  }

  // 协议、内核、传输方式或安全层变化后，不再受支持的取值取第一个可用值
  normalize(matrix: ProxyMatrix) {
    if (!matrix.entry(this.protocol, this.core)) {
      this.core = matrix.coresFor(this.protocol)[0] ?? this.core
    }
    const entry = matrix.entry(this.protocol, this.core)
    if (!entry) {
      return
    }
    this.transport.type = InboundDraft.pick(entry.transports, this.transport.type)
    this.security.type = InboundDraft.pick(entry.securities.filter((s) => this.securityAllowed(s)), this.security.type)
    const flows = (entry.options.flows ?? []).filter((flow) => this.flowAllowed(flow))
    this.settings.flow = InboundDraft.pick(flows, this.settings.flow)
    this.settings.method = InboundDraft.pick(entry.options.methods ?? [], this.settings.method)
  }

  // REALITY 不能用于 WebSocket 和 HTTPUpgrade
  securityAllowed(type: SecurityType): boolean {
    return type !== 'reality' || (this.transport.type !== 'ws' && this.transport.type !== 'httpupgrade')
  }

  // xtls-rprx-vision 要求传输方式为 TCP、安全层为 TLS 或 REALITY
  flowAllowed(flow: string): boolean {
    return flow !== VISION_FLOW || (this.transport.type === 'tcp' && this.security.type !== 'none')
  }

  // 当前加密方式要求的密钥字节数，不需要密钥时为 null
  keyBytes(): number | null {
    return SS2022_KEY_BYTES[this.settings.method] ?? null
  }

  passwordValid(): boolean {
    const bytes = this.keyBytes()
    return bytes === null || InboundDraft.decodedLength(this.settings.password.trim()) === bytes
  }

  // 加密方式切换后，长度不符的密钥清空
  fitPassword() {
    const bytes = this.keyBytes()
    if (bytes === null || InboundDraft.decodedLength(this.settings.password.trim()) !== bytes) {
      this.settings.password = ''
    }
  }

  generatePassword() {
    const bytes = crypto.getRandomValues(new Uint8Array(this.keyBytes() ?? 0))
    this.settings.password = btoa(String.fromCharCode(...bytes))
  }

  addShortId() {
    this.security.reality.short_ids = [...this.security.reality.short_ids, InboundDraft.randomShortId()]
  }

  // 换证书后，域名为空或不被新证书覆盖时改为第一个候选，没有候选则清空
  fitServerName(domains: string[]) {
    const tls = this.security.tls
    if (tls.server_name.trim() === '' || !CertDomains.covers(domains, tls.server_name)) {
      tls.server_name = CertDomains.candidates(domains)[0] ?? ''
    }
  }

  toInput(): InboundInput {
    return {
      port: this.port ?? 0,
      listen: this.listen.trim(),
      remark: this.remark.trim(),
      enabled: this.enabled,
      protocol: this.protocol,
      core: this.core,
      transport: this.transportInput(),
      security: this.securityInput(),
      settings: this.settingsInput(),
    }
  }

  private transportInput(): Transport {
    const { type, path, host, service_name, mode } = this.transport
    switch (type) {
      case 'tcp':
        return { type }
      case 'ws':
      case 'httpupgrade':
        return { type, path: path.trim(), host: host.trim() }
      case 'grpc':
        return { type, service_name: service_name.trim() }
      case 'xhttp':
        return { type, path: path.trim(), host: host.trim(), mode }
      default: {
        const unknown: never = type
        throw new Error(`unknown transport: ${unknown}`)
      }
    }
  }

  private securityInput(): Security {
    const { type, tls, reality } = this.security
    switch (type) {
      case 'none':
        return { type }
      case 'tls':
        return {
          type,
          tls: { certificate_id: tls.certificate_id ?? 0, server_name: tls.server_name.trim(), alpn: tls.alpn },
        }
      case 'reality':
        return {
          type,
          reality: {
            target: reality.target.trim(),
            server_names: reality.server_names,
            private_key: reality.private_key.trim(),
            short_ids: reality.short_ids,
          },
        }
      default: {
        const unknown: never = type
        throw new Error(`unknown security: ${unknown}`)
      }
    }
  }

  private settingsInput(): InboundSettings {
    const s = this.settings
    switch (this.protocol) {
      case 'vless':
        return { flow: s.flow }
      case 'vmess':
      case 'trojan':
        return {}
      case 'shadowsocks':
        return { method: s.method, password: s.password.trim() }
      default: {
        const unknown: never = this.protocol
        throw new Error(`unknown protocol: ${unknown}`)
      }
    }
  }

  static randomPort(): number {
    return 10000 + Math.floor(Math.random() * 50001)
  }

  static randomShortId(): string {
    return Array.from(crypto.getRandomValues(new Uint8Array(4)), (b) => b.toString(16).padStart(2, '0')).join('')
  }

  static isIP(value: string): boolean {
    if (IPV4.test(value)) {
      return true
    }
    // URL 解析器按 RFC 校验方括号内的 IPv6 地址
    return value.includes(':') && URL.canParse(`http://[${value}]/`)
  }

  // host:port，IPv6 写成 [::1]:443
  static isHostPort(value: string): boolean {
    const match = /^(\[[^\]\s]+\]|[^:\s[\]]+):(\d{1,5})$/.exec(value)
    const port = Number(match?.[2])
    return match !== null && port >= 1 && port <= 65535
  }

  static isShortId(value: string): boolean {
    return SHORT_ID.test(value)
  }

  // 标准 base64 解码后的字节数，格式不对时为 null
  static decodedLength(value: string): number | null {
    if (!STD_BASE64.test(value)) {
      return null
    }
    return (value.length / 4) * 3 - (value.match(/=/g)?.length ?? 0)
  }

  private static pick<T>(options: T[], current: T): T {
    return options.length === 0 || options.includes(current) ? current : (options[0] ?? current)
  }
}
