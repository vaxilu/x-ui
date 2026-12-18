import i18n from 'i18next'
import LanguageDetector from 'i18next-browser-languagedetector'
import { initReactI18next } from 'react-i18next'

import ar from './ar'
import enUS from './en-US'
import zhCN from './zh-CN'
import zhTW from './zh-TW'

// 简体中文是文案的类型基准，其他语言的键名必须与之一致；
// 有单复数区分的语言额外写 key_one 等后缀键，key 本身作为 other 形式
type Translation<T> = { [K in keyof T]: T[K] extends string ? string : Translation<T[K]> } & {
  [plural: `${string}_${'zero' | 'one' | 'two' | 'few' | 'many'}`]: string
}

export type Messages = Translation<typeof zhCN>

export type Locale = 'zh-CN' | 'zh-TW' | 'en-US' | 'ar'

declare module 'i18next' {
  interface CustomTypeOptions {
    resources: { translation: typeof zhCN }
  }
}

// 语言菜单里用各语言自己的写法显示
export const LOCALES: { value: Locale; label: string }[] = [
  { value: 'zh-CN', label: '简体中文' },
  { value: 'zh-TW', label: '繁體中文' },
  { value: 'en-US', label: 'English' },
  { value: 'ar', label: 'العربية' },
]

// 浏览器语言归到支持的四种之一，归不上的原样返回，由 supportedLngs 过滤后回落到英文
function matchLocale(lang: string): string {
  const l = lang.toLowerCase()
  if (l === 'zh-tw' || l === 'zh-hk' || l === 'zh-mo' || l.startsWith('zh-hant')) {
    return 'zh-TW'
  }
  if (l === 'zh' || l.startsWith('zh-')) {
    return 'zh-CN'
  }
  if (l === 'ar' || l.startsWith('ar-')) {
    return 'ar'
  }
  if (l === 'en' || l.startsWith('en-')) {
    return 'en-US'
  }
  return lang
}

i18n.on('languageChanged', (lng) => {
  document.documentElement.lang = lng
  document.documentElement.dir = i18n.dir(lng)
})

i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources: {
      'zh-CN': { translation: zhCN },
      'zh-TW': { translation: zhTW },
      'en-US': { translation: enUS },
      ar: { translation: ar },
    },
    supportedLngs: LOCALES.map((l) => l.value),
    fallbackLng: 'en-US',
    interpolation: { escapeValue: false },
    detection: {
      order: ['localStorage', 'navigator'],
      lookupLocalStorage: 'x-ui.locale',
      convertDetectedLanguage: matchLocale,
    },
  })

export default i18n
