import { api } from './client'
import type { Role } from './user'

export interface LoginResult {
  token: string
  username: string
}

export interface CurrentUser {
  id: number
  username: string
  role: Role
}

export class AuthApi {
  static login(username: string, password: string): Promise<LoginResult> {
    return api.post<LoginResult>('/login', { username, password })
  }

  static me(): Promise<CurrentUser> {
    return api.get<CurrentUser>('/me')
  }
}
