export class ApiError extends Error {
  // status 为 0 表示请求没有到达服务器（网络错误）
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message)
  }
}

interface ApiClientOptions {
  token: () => string | null
  // 带 token 的请求返回 401 时调用：token 已失效
  onUnauthorized: () => void
}

export class ApiClient {
  private options: ApiClientOptions = { token: () => null, onUnauthorized: () => {} }

  configure(options: ApiClientOptions) {
    this.options = options
  }

  get<T>(path: string): Promise<T> {
    return this.request<T>('GET', path)
  }

  post<T>(path: string, body?: unknown): Promise<T> {
    return this.request<T>('POST', path, body)
  }

  put<T>(path: string, body?: unknown): Promise<T> {
    return this.request<T>('PUT', path, body)
  }

  delete<T>(path: string): Promise<T> {
    return this.request<T>('DELETE', path)
  }

  private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {}
    const token = this.options.token()
    if (token) {
      headers.Authorization = `Bearer ${token}`
    }
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json'
    }

    let res: Response
    try {
      res = await fetch(`/api${path}`, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
      })
    } catch (e) {
      throw new ApiError(0, e instanceof Error ? e.message : String(e))
    }

    const payload = (await res.json().catch(() => ({}))) as { msg?: string; data?: T }
    if (!res.ok) {
      if (res.status === 401 && token) {
        this.options.onUnauthorized()
      }
      throw new ApiError(res.status, payload.msg ?? res.statusText)
    }
    return payload.data as T
  }
}

export const api = new ApiClient()
