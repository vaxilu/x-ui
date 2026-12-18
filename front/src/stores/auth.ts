import { create } from 'zustand'

import { AuthApi } from '@/api/auth'

const TOKEN_KEY = 'x-ui.token'

interface AuthState {
  token: string | null
  username: string
  // 由 fetchMe 填入，0 表示还没取到
  id: number
  login: (name: string, password: string) => Promise<void>
  fetchMe: () => Promise<void>
  logout: () => void
}

export const useAuthStore = create<AuthState>()((set) => ({
  token: localStorage.getItem(TOKEN_KEY),
  username: '',
  id: 0,

  async login(name, password) {
    const result = await AuthApi.login(name, password)
    localStorage.setItem(TOKEN_KEY, result.token)
    set({ token: result.token, username: result.username })
  },

  async fetchMe() {
    const me = await AuthApi.me()
    set({ id: me.id, username: me.username })
  },

  logout() {
    localStorage.removeItem(TOKEN_KEY)
    set({ token: null, username: '', id: 0 })
  },
}))
